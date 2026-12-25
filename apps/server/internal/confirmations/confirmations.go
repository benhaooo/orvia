// Package confirmations 让有副作用的操作等发起人同意后再执行。worker 展示一张确认卡片并等待；
// 发起人在飞书卡片或网页上决定，接入层把决定写进 confirmations，再通过 notify.Confirmation 唤醒 worker。
package confirmations

import (
	"context"
	"encoding/json"
	"log/slog"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
	"orvia/internal/platform/notify"
)

const timeout = 10 * time.Minute

// Presenter 把卡片展示给员工。同一张卡片变化后再次调用，更新原来的那张。
type Presenter interface {
	ShowCard(ctx context.Context, c Card) error
}

type Service struct {
	pool *db.Pool
	q    *query.Queries
	hub  *notify.Hub
}

func New(pool *db.Pool, hub *notify.Hub) *Service {
	return &Service{pool: pool, q: query.New(pool), hub: hub}
}

type Request struct {
	RunID string
	// 问的时候，最后一个已经开始的工具调用。
	AfterCallID string
	Items       []Item
	Present     Presenter
}

// Asked 是一张有了结论的卡片，只由发起的 worker 使用。
type Asked struct {
	s       *Service
	present Presenter
	card    Card
}

// Status 是 StatusConfirmed、StatusCancelled 或 StatusExpired。只有 StatusConfirmed 才能执行，每执行完一项调用一次 Report。
func (a *Asked) Status() Status { return a.card.Status }

// Ask 展示卡片，等到发起人决定、超过 10 分钟或 ctx 结束；ctx 结束算取消。
func (s *Service) Ask(ctx context.Context, r Request) (*Asked, error) {
	raw, err := json.Marshal(r.Items)
	if err != nil {
		return nil, err
	}
	id, err := s.q.CreateConfirmation(ctx, query.CreateConfirmationParams{RunID: r.RunID, AfterCallID: r.AfterCallID, Items: raw})
	if err != nil {
		return nil, err
	}
	a := &Asked{s: s, present: r.Present, card: Card{ID: id, Status: StatusPending, Items: slices.Clone(r.Items)}}

	// 先订阅，再展示和查询：在那之前提交的决定由查询读到，之后的由通知唤醒；监听断开期间的由 Resync 补上。
	wake := make(chan struct{}, 1)
	off := s.hub.SubscribeKey(notify.Confirmation, id, func(string) {
		select {
		case wake <- struct{}{}:
		default:
		}
	})
	defer off()
	a.show(ctx)

	a.card.Status, err = s.wait(ctx, id, wake)
	if err != nil {
		return nil, err
	}
	a.show(context.WithoutCancel(ctx))
	return a, nil
}

// wait 等到卡片不再是 StatusPending，返回它的状态。
func (s *Service) wait(ctx context.Context, id string, wake <-chan struct{}) (Status, error) {
	bg := context.WithoutCancel(ctx)
	deadline, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	// 第一次监听就绪之前收不到任何通知，包括 Resync，那时提交的决定会漏掉。
	_ = s.hub.Ready(deadline)
	for {
		row, err := s.q.Confirmation(bg, id)
		if err != nil || Status(row.Status) != StatusPending {
			return Status(row.Status), err
		}
		select {
		case <-wake:
		case <-deadline.Done():
			end := StatusExpired
			if ctx.Err() != nil {
				end = StatusCancelled
			}
			// 发起人可能正好在这时决定了，以先写进去的为准，由下一次查询读出。
			if _, err := s.q.DecideConfirmation(bg, query.DecideConfirmationParams{ID: id, Status: string(end)}); err != nil {
				return "", err
			}
		}
	}
}

// Report 记下第 i 项的执行结果并更新卡片。最后一项执行完，卡片变成 StatusDone 或 StatusFailed。
func (a *Asked) Report(ctx context.Context, i int, ok bool, detail string) {
	c := &a.card
	// 展示过的内容可能还在排队写出，不能直接改。
	c.Items = slices.Clone(c.Items)
	it := &c.Items[i]
	it.Status, it.Detail = StatusDone, detail
	if !ok {
		it.Status = StatusFailed
	}
	if !slices.ContainsFunc(c.Items, func(it Item) bool { return it.Status == "" }) {
		c.Status = StatusDone
		if c.Failed() > 0 {
			c.Status = StatusFailed
		}
	}
	raw, err := json.Marshal(c.Items)
	if err == nil {
		_, err = a.s.q.SaveConfirmationResults(ctx, query.SaveConfirmationResultsParams{ID: c.ID, Status: string(c.Status), Items: raw})
	}
	if err != nil {
		slog.Warn("save confirmation results", "confirmation", c.ID, "err", err)
	}
	a.show(ctx)
}

func (a *Asked) show(ctx context.Context) {
	if err := a.present.ShowCard(ctx, a.card); err != nil {
		slog.Warn("show confirmation", "confirmation", a.card.ID, "err", err)
	}
}

// FeishuReply 是点了飞书卡片上的按钮之后，回给员工的提示和卡片。
type FeishuReply struct {
	ToastType    string
	ToastContent string
	// 为 nil 时卡片不变。
	Card *Card
}

// DecideFromFeishu 处理飞书卡片上的按钮；飞书要求 3 秒内返回。decision 是 StatusConfirmed 或 StatusCancelled。
func (s *Service) DecideFromFeishu(ctx context.Context, id, operatorOpenID string, decision Status) FeishuReply {
	row, err := s.q.Confirmation(ctx, id)
	if err != nil {
		return FeishuReply{ToastType: "error", ToastContent: "找不到这个操作"}
	}
	openID, err := s.q.FeishuOpenID(ctx, row.UserID)
	if err != nil || openID != operatorOpenID {
		return FeishuReply{ToastType: "warning", ToastContent: "只有发起请求的人可以确认"}
	}
	if active, err := s.q.UserActive(ctx, row.UserID); err != nil || !active {
		return FeishuReply{ToastType: "warning", ToastContent: "你的账号已停用，不能确认"}
	}
	decided, err := s.decide(ctx, id, decision)
	if err == nil {
		// 已经处理过时，卡片可能还停在旧的样子，例如服务重启过，所以也带上现在的内容。
		row, err = s.q.Confirmation(ctx, id)
	}
	if err != nil {
		return FeishuReply{ToastType: "error", ToastContent: "处理失败，请稍后重试"}
	}
	card, err := CardOf(id, row.Status, row.Items)
	if err != nil {
		return FeishuReply{ToastType: "error", ToastContent: "处理失败，请稍后重试"}
	}
	switch {
	case !decided:
		return FeishuReply{ToastType: "info", ToastContent: "这个操作已经处理过了", Card: &card}
	case decision == StatusConfirmed:
		return FeishuReply{ToastType: "success", ToastContent: "已确认", Card: &card}
	}
	return FeishuReply{ToastType: "success", ToastContent: "已取消", Card: &card}
}

// DecideFromWeb 处理网页上的确认按钮。卡片不是这名成员的，或已经处理过时，返回 false。
func (s *Service) DecideFromWeb(ctx context.Context, userID, id string, decision Status) (bool, error) {
	row, err := s.q.Confirmation(ctx, id)
	if db.NoRows(err) || (err == nil && row.UserID != userID) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return s.decide(ctx, id, decision)
}

// decide 写入决定，并在同一事务通知等待的 worker。
func (s *Service) decide(ctx context.Context, id string, decision Status) (bool, error) {
	var n int64
	err := db.Tx(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		if n, err = query.New(tx).DecideConfirmation(ctx, query.DecideConfirmationParams{ID: id, Status: string(decision)}); err != nil || n == 0 {
			return err
		}
		return s.hub.Publish(ctx, tx, notify.Confirmation, id)
	})
	return err == nil && n > 0, err
}
