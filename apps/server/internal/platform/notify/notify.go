package notify

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
)

// The channels. Payloads stay small (ids, short JSON): NOTIFY caps them at 8 KB.
const (
	// Conv: a UI event was written for a conversation. Payload: the conversation id; listeners read the events table.
	Conv = "orvia_conv"
	// Abort: someone pressed stop. Payload: the run id; whichever worker runs it stops.
	Abort = "orvia_abort"
	// Activity: live activity of a tenant for the admin atlas. Payload: "<tenant id>|<json>".
	Activity = "orvia_activity"
	// Channels: an entry point's configuration changed; every process reloads. Payload: the platform.
	Channels = "orvia_channels"
	// Action: a pending action was confirmed or cancelled. Payload: the action id; the worker waiting on it re-reads
	// pending_actions.
	Action = "orvia_action"
)

var all = []string{Conv, Abort, Activity, Channels, Action}

// Resync is delivered to every subscriber after the listening connection was re-established: anything sent while it
// was down is lost, so subscribers should re-read whatever they follow.
const Resync = ""

type Notifier interface {
	Publish(ctx context.Context, q query.DBTX, channel, payload string) error
}

type Hub struct {
	cfg *pgx.ConnConfig

	mu sync.Mutex
	// channel → key → subscriber id → fn; key "" takes every payload.
	subs  map[string]map[string]map[int]func(string)
	next  int
	ready chan struct{}
	once  sync.Once
}

func New(pool *db.Pool) *Hub {
	return &Hub{cfg: pool.Config().ConnConfig.Copy(), subs: map[string]map[string]map[int]func(string){}, ready: make(chan struct{})}
}

// Publish sends a notification. Pass a transaction to deliver it only if the transaction commits.
func (h *Hub) Publish(ctx context.Context, q query.DBTX, channel, payload string) error {
	return query.New(q).Notify(ctx, query.NotifyParams{Channel: channel, Payload: payload})
}

// Subscribe calls fn with every payload on the channel (and Resync after a reconnect) until the returned function is called.
// fn runs on the listener goroutine and must not block.
func (h *Hub) Subscribe(channel string, fn func(payload string)) (unsubscribe func()) {
	return h.subscribe(channel, "", fn)
}

// SubscribeKey is Subscribe for channels whose payload is an id: fn gets only that payload (and Resync), and a
// notification costs one lookup instead of a call to every subscriber of the channel.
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
		// Keys are ids that come and go: an emptied one is dropped, or the map would keep every id ever followed.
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

func (h *Hub) Run(ctx context.Context) {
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

func SplitKey(payload string) (key, rest string) {
	key, rest, _ = strings.Cut(payload, "|")
	return key, rest
}
