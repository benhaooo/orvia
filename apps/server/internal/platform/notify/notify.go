package notify

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
)

// Postgres LISTEN/NOTIFY 频道定义。受限于 NOTIFY 单条载荷 8 KB 上限，这里只传递 ID 或精简 JSON。
const (
	// Conv：会话写入了新的 UI 事件；载荷为会话 ID，订阅方收到后需自行回查 live_events 表。
	Conv = "orvia_conv"
	// Abort：用户触发了中止；载荷为 run ID，持有该运行的 worker 收到后终止执行。
	Abort = "orvia_abort"
	// Activity：实时动态，供管理后台全景展示；载荷为 JSON。
	Activity = "orvia_activity"
	// FeishuApp：飞书应用配置变更，各进程重新读取 feishu_app 表；载荷固定为 Resync。
	FeishuApp = "orvia_feishu_app"
	// Confirmation：员工对确认卡片做了决定；载荷为 confirmations 的 ID，等待中的 worker 收到后重读这一行。
	Confirmation = "orvia_confirmation"
)

var all = []string{Conv, Abort, Activity, FeishuApp, Confirmation}

// Resync 在监听连接断线重连后派发给所有订阅方：断线期间的通知会丢失，订阅方应据此主动回源同步最新状态。
const Resync = ""

type Notifier interface {
	Publish(ctx context.Context, q query.DBTX, channel, payload string) error
}

type Hub struct {
	cfg *pgx.ConnConfig

	mu sync.Mutex
	// channel → key → subscriber id → fn；key 为 "" 时接收该 channel 的全部载荷。
	subs  map[string]map[string]map[int]func(string)
	next  int
	ready chan struct{}
	once  sync.Once
	done  chan struct{}
}

func New(pool *db.Pool) *Hub {
	return &Hub{cfg: pool.Config().ConnConfig.Copy(), subs: map[string]map[string]map[int]func(string){}, ready: make(chan struct{}), done: make(chan struct{})}
}

// Publish 发送通知；若传入事务 tx，则仅在事务提交后才会实际投递给监听方。
func (h *Hub) Publish(ctx context.Context, q query.DBTX, channel, payload string) error {
	return query.New(q).Notify(ctx, query.NotifyParams{Channel: channel, Payload: payload})
}

// Subscribe 订阅指定 channel 的全部载荷（重连时会收到 Resync），直至调用返回的取消函数。fn 在监听 goroutine 中同步执行，不可阻塞。
func (h *Hub) Subscribe(channel string, fn func(payload string)) (unsubscribe func()) {
	return h.subscribe(channel, "", fn)
}

// SubscribeKey 针对载荷为 ID 的 channel 做精确订阅：fn 仅收到匹配该 key 的通知（及 Resync），派发时只需单次查表而无需广播给同 channel 的所有订阅者。
func (h *Hub) SubscribeKey(channel, key string, fn func(payload string)) (unsubscribe func()) {
	return h.subscribe(channel, key, fn)
}

func (h *Hub) subscribe(channel, key string, fn func(string)) func() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.subs[channel] == nil {
		h.subs[channel] = map[string]map[int]func(string){}
	}
	if h.subs[channel][key] == nil {
		h.subs[channel][key] = map[int]func(string){}
	}
	id := h.next
	h.next++
	h.subs[channel][key][id] = fn
	return func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		delete(h.subs[channel][key], id)
		// key 多为临时会话或任务 ID，清空后立即删掉映射，避免长期运行导致内存无限增长。
		if len(h.subs[channel][key]) == 0 {
			delete(h.subs[channel], key)
		}
	}
}

func (h *Hub) Ready(ctx context.Context) error {
	select {
	case <-h.ready:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Done 在 Run 结束后关闭。此后不会再有通知，长期等待通知的一方（如网页的推送连接）应当退出。
func (h *Hub) Done() <-chan struct{} { return h.done }

func (h *Hub) Run(ctx context.Context) {
	defer close(h.done)
	backoff := time.Second
	first := true
	for ctx.Err() == nil {
		err := h.listen(ctx, func() {
			backoff = time.Second
			h.once.Do(func() { close(h.ready) })
			if !first {
				h.deliverAll(Resync)
			}
			first = false
		})
		if ctx.Err() != nil {
			return
		}
		slog.Warn("notification listener disconnected, reconnecting", "err", err, "in", backoff)
		select {
		case <-time.After(backoff):
		case <-ctx.Done():
			return
		}
		backoff = min(backoff*2, 30*time.Second)
	}
}

func (h *Hub) listen(ctx context.Context, onListening func()) error {
	conn, err := pgx.ConnectConfig(ctx, h.cfg)
	if err != nil {
		return err
	}
	defer conn.Close(context.Background())
	for _, ch := range all {
		if _, err := conn.Exec(ctx, "listen "+pgx.Identifier{ch}.Sanitize()); err != nil {
			return err
		}
	}
	onListening()
	for {
		n, err := conn.WaitForNotification(ctx)
		if err != nil {
			return err
		}
		h.deliver(n.Channel, n.Payload)
	}
}

func (h *Hub) deliver(channel, payload string) {
	h.mu.Lock()
	var fns []func(string)
	add := func(m map[int]func(string)) {
		for _, fn := range m {
			fns = append(fns, fn)
		}
	}
	if payload == Resync {
		for _, m := range h.subs[channel] {
			add(m)
		}
	} else {
		add(h.subs[channel][""])
		add(h.subs[channel][payload])
	}
	h.mu.Unlock()
	for _, fn := range fns {
		fn(payload)
	}
}

func (h *Hub) deliverAll(payload string) {
	for _, ch := range all {
		h.deliver(ch, payload)
	}
}
