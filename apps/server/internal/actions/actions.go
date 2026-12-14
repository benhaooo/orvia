// actions 让带副作用的操作暂停并等待发起人确认。worker 展示确认请求（飞书卡片或 Web 事件）并阻塞等待；
// 用户通过 gateway（卡片按钮或 Web API）提交决定后写入 pending_actions，并通过 notify.Action 唤醒等待中的 worker。
package actions

import (
	"context"
	"encoding/json"
	"log/slog"
	"maps"
	"time"

	"github.com/jackc/pgx/v5"

	"orvia/internal/agent"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
	"orvia/internal/platform/notify"
)

const confirmTimeout = 10 * time.Minute

type Presenter interface {
	Show(ctx context.Context, s ConfirmState) error
	Update(ctx context.Context, s ConfirmState) error
}

type Shown struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

type Request struct {
	ToolCallID string
	TenantID   string
	RunID      string
	UserID     string
	Kind       string
	Payload    map[string]any
	Shown      Shown
	Present    Presenter
}

type Service struct {
	pool *db.Pool
	q    *query.Queries
	hub  *notify.Hub
}

func New(pool *db.Pool, hub *notify.Hub) *Service {
	return &Service{pool: pool, q: query.New(pool), hub: hub}
}

// Action 由 Request 返回给调用方持有，使 presenter 的生命周期与本次调用绑定：若调用方因取消、超时或失败未能走到 Finish，Service 中不会残留状态。
type Action struct {
	ID      string
	s       *Service
	present Presenter
	shown   Shown
}

// Request 展示确认请求并等待决定、超时或 ctx 结束，最终状态为 confirmed、cancelled 或 expired。仅当返回 "confirmed" 时，调用方才应继续调用 Finish。
func (s *Service) Request(ctx context.Context, r Request) (*Action, Status, error) {
	payload := map[string]any{}
	maps.Copy(payload, r.Payload)
	payload["shown"] = r.Shown
	raw, _ := json.Marshal(payload)
	if r.ToolCallID == "" {
		r.ToolCallID = agent.ToolCallID(ctx)
	}
	id, err := s.q.CreatePendingAction(ctx, query.CreatePendingActionParams{TenantID: r.TenantID, RunID: &r.RunID, UserID: r.UserID, Kind: r.Kind, Payload: raw, ToolCallID: db.NilIfEmpty(r.ToolCallID)})
	if err != nil {
		return nil, "", err
	}
	a := &Action{ID: id, s: s, present: r.Present, shown: r.Shown}

	// 在 Show 和首次查询之前先完成订阅：此前已提交的决定会在首次查询时读到，之后的决定会通过通知唤醒（若当时监听断开，则由 Resync 补齐）。
	wake := make(chan struct{}, 1)
	off := s.hub.SubscribeKey(notify.Action, id, func(string) {
		select {
		case wake <- struct{}{}:
		default:
		}
	})
	defer off()

	if err := r.Present.Show(ctx, a.state(StatusPending, "")); err != nil {
		slog.Warn("show confirmation", "err", err)
	}

	bg := context.WithoutCancel(ctx)
	deadline, cancel := context.WithTimeout(ctx, confirmTimeout)
	defer cancel()
	// 在 hub 首次 LISTEN 就绪前不会收到任何通知（包括 Resync），否则期间提交的决定会被漏掉。
	_ = s.hub.Ready(deadline)
	var end Status
	for end == "" {
		cur, err := s.q.PendingAction(bg, id)
		if err != nil {
			return a, "", err
		}
		if Status(cur.Status) != StatusPending {
			_ = r.Present.Update(bg, a.state(Status(cur.Status), ""))
			return a, Status(cur.Status), nil
		}
		select {
		case <-wake:
		case <-deadline.Done():
			end = StatusExpired
			if ctx.Err() != nil {
				end = StatusCancelled
			}
		}
	}
	n, err := s.q.DecidePendingAction(bg, query.DecidePendingActionParams{ID: id, Status: string(end)})
	if err != nil {
		return a, "", err
	}
	cur, err := s.q.PendingAction(bg, id)
	if err != nil {
		return a, "", err
	}
	if n > 0 || Status(cur.Status) != StatusConfirmed {
		_ = r.Present.Update(bg, a.state(Status(cur.Status), ""))
	}
	return a, Status(cur.Status), nil
}

func (a *Action) Finish(ctx context.Context, status Status, detail string) {
	if n, err := a.s.q.SetPendingActionStatus(ctx, query.SetPendingActionStatusParams{ID: a.ID, Status: string(status), Detail: db.NilIfEmpty(detail)}); err != nil || n != 1 {
		slog.Warn("finish action", "rows", n, "err", err)
		return
	}
	if err := a.present.Update(ctx, a.state(status, detail)); err != nil {
		slog.Warn("update confirmation", "err", err)
	}
}

func (a *Action) state(status Status, detail string) ConfirmState {
	return ConfirmState{ActionID: a.ID, Title: a.shown.Title, Body: a.shown.Body, Status: status, Detail: detail}
}

// DecideFromFeishu 处理飞书卡片按钮回调（飞书要求在 3 秒内返回响应）。
func (s *Service) DecideFromFeishu(ctx context.Context, appID, actionID, operatorOpenID string, decision Status) DecisionResult {
	row, err := s.q.PendingAction(ctx, actionID)
	if err != nil {
		return DecisionResult{ToastType: "error", ToastContent: "找不到这个操作"}
	}
	var payload struct {
		Shown Shown `json:"shown"`
	}
	_ = json.Unmarshal(row.Payload, &payload)
	ident, err := s.q.IdentityOfUser(ctx, query.IdentityOfUserParams{UserID: row.UserID, AppID: appID})
	if err != nil || ident.ExternalID != operatorOpenID {
		return DecisionResult{ToastType: "warning", ToastContent: "只有发起请求的人可以确认"}
	}
	if active, err := s.q.UserActive(ctx, row.UserID); err != nil || !active {
		return DecisionResult{ToastType: "warning", ToastContent: "你的账号已停用，不能确认"}
	}
	ok, err := s.record(ctx, actionID, string(decision))
	if err != nil {
		return DecisionResult{ToastType: "error", ToastContent: "处理失败，请稍后重试"}
	}
	if !ok {
		return DecisionResult{ToastType: "info", ToastContent: "这个操作已经处理过了"}
	}
	toast := "已取消"
	if decision == StatusConfirmed {
		toast = "已确认"
	}
	return DecisionResult{
		ToastType: "success", ToastContent: toast,
		State: &ConfirmState{ActionID: actionID, Title: payload.Shown.Title, Body: payload.Shown.Body, Status: decision},
	}
}

// DecideFromWeb 处理 Web 端确认按钮；若操作不属于该用户或已被处理，则返回 false。
func (s *Service) DecideFromWeb(ctx context.Context, userID, actionID, decision string) (bool, error) {
	row, err := s.q.PendingAction(ctx, actionID)
	if db.NoRows(err) || (err == nil && row.UserID != userID) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return s.record(ctx, actionID, decision)
}

// record 在同一事务内发送通知，确保决定对其他连接可见的瞬间再唤醒等待中的 worker。
func (s *Service) record(ctx context.Context, actionID, decision string) (bool, error) {
	var n int64
	err := db.Tx(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		if n, err = query.New(tx).DecidePendingAction(ctx, query.DecidePendingActionParams{ID: actionID, Status: decision}); err != nil || n == 0 {
			return err
		}
		return s.hub.Publish(ctx, tx, notify.Action, actionID)
	})
	return err == nil && n > 0, err
}
