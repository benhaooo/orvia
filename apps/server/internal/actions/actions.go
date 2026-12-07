// Package actions makes side effects wait for the requester's confirmation. The worker shows the request (a Feishu
// card or a web event) and waits; the decision arrives at a gateway (card button or web API), is recorded in
// pending_actions and announced on notify.Action, which wakes the waiting worker.
package actions

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"

	"orvia/internal/feishu"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
	"orvia/internal/platform/notify"
)

const confirmTimeout = 10 * time.Minute

type Presenter interface {
	Show(ctx context.Context, s feishu.ConfirmState) error
	Update(ctx context.Context, s feishu.ConfirmState) error
}

type Shown struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

type Request struct {
	TenantID string
	RunID    string
	UserID   string
	Kind     string
	Payload  map[string]any
	Shown    Shown
	Present  Presenter
}

type Service struct {
	pool *db.Pool
	q    *query.Queries
	hub  *notify.Hub
}

func New(pool *db.Pool, hub *notify.Hub) *Service {
	return &Service{pool: pool, q: query.New(pool), hub: hub}
}

// Action is what Request hands back, so the presenter lives only as long as the caller holds it: a caller that never
// gets to Finish (cancelled, timed out, failed) leaves nothing behind in the Service.
type Action struct {
	ID      string
	s       *Service
	present Presenter
	shown   Shown
}

// Request shows a confirmation and waits for the decision (or the timeout, or ctx ending): confirmed, cancelled
// or expired. Only after "confirmed" is the caller expected to call Finish.
func (s *Service) Request(ctx context.Context, r Request) (*Action, string, error) {
	payload := map[string]any{}
	for k, v := range r.Payload {
		payload[k] = v
	}
	payload["shown"] = r.Shown
	raw, _ := json.Marshal(payload)
	id, err := s.q.CreatePendingAction(ctx, query.CreatePendingActionParams{TenantID: r.TenantID, RunID: &r.RunID, UserID: r.UserID, Kind: r.Kind, Payload: raw})
	if err != nil {
		return nil, "", err
	}
	a := &Action{ID: id, s: s, present: r.Present, shown: r.Shown}

	// Subscribed before Show and before the first read: a decision committed earlier is seen by the read, a later
	// one wakes us (or Resync does, if the listener was down when it was sent).
	wake := make(chan struct{}, 1)
	off := s.hub.SubscribeKey(notify.Action, id, func(string) {
		select {
		case wake <- struct{}{}:
		default:
		}
	})
	defer off()

	if err := r.Present.Show(ctx, a.state("pending", "")); err != nil {
		slog.Warn("show confirmation", "err", err)
	}

	bg := context.WithoutCancel(ctx)
	deadline, cancel := context.WithTimeout(ctx, confirmTimeout)
	defer cancel()
	// Before the hub's first LISTEN nothing is delivered, not even Resync: a decision made then would go unnoticed.
	_ = s.hub.Ready(deadline)
	end := ""
	for end == "" {
		cur, err := s.q.PendingAction(bg, id)
		if err != nil {
			return a, "", err
		}
		if cur.Status != "pending" {
			_ = r.Present.Update(bg, a.state(cur.Status, ""))
			return a, cur.Status, nil
		}
		select {
		case <-wake:
		case <-deadline.Done():
			end = "expired"
			if ctx.Err() != nil {
				end = "cancelled"
			}
		}
	}
	n, err := s.q.DecidePendingAction(bg, query.DecidePendingActionParams{ID: id, Status: end})
	if err != nil {
		return a, "", err
	}
	cur, err := s.q.PendingAction(bg, id)
	if err != nil {
		return a, "", err
	}
	if n > 0 || cur.Status != "confirmed" {
		_ = r.Present.Update(bg, a.state(cur.Status, ""))
	}
	return a, cur.Status, nil
}

func (a *Action) Finish(ctx context.Context, status, detail string) {
	if err := a.s.q.SetPendingActionStatus(ctx, query.SetPendingActionStatusParams{ID: a.ID, Status: status}); err != nil {
		slog.Warn("finish action", "err", err)
	}
	if err := a.present.Update(ctx, a.state(status, detail)); err != nil {
		slog.Warn("update confirmation", "err", err)
	}
}

func (a *Action) state(status, detail string) feishu.ConfirmState {
	return feishu.ConfirmState{ActionID: a.ID, Title: a.shown.Title, Body: a.shown.Body, Status: status, Detail: detail}
}

// DecideFromFeishu handles a card button (must answer within 3 s).
func (s *Service) DecideFromFeishu(ctx context.Context, appID, actionID, operatorOpenID, decision string) feishu.CardResponse {
	row, err := s.q.PendingAction(ctx, actionID)
	if err != nil {
		return feishu.CardResponse{ToastType: "error", ToastContent: "找不到这个操作"}
	}
	var payload struct {
		Shown Shown `json:"shown"`
	}
	_ = json.Unmarshal(row.Payload, &payload)
	ident, err := s.q.IdentityOfUser(ctx, query.IdentityOfUserParams{UserID: row.UserID, AppID: appID})
	if err != nil || ident.ExternalID != operatorOpenID {
		return feishu.CardResponse{ToastType: "warning", ToastContent: "只有发起请求的人可以确认"}
	}
	ok, err := s.record(ctx, actionID, decision)
	if err != nil {
		return feishu.CardResponse{ToastType: "error", ToastContent: "处理失败，请稍后重试"}
	}
	if !ok {
		return feishu.CardResponse{ToastType: "info", ToastContent: "这个操作已经处理过了"}
	}
	toast := "已取消"
	if decision == "confirmed" {
		toast = "已确认"
	}
	return feishu.CardResponse{ToastType: "success", ToastContent: toast,
		Card: feishu.ConfirmCardObject(feishu.ConfirmState{ActionID: actionID, Title: payload.Shown.Title, Body: payload.Shown.Body, Status: decision})}
}

// DecideFromWeb handles the web button. False if the action isn't this user's or was already decided.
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

// record notifies in the same transaction, so the waiting worker is woken exactly when the decision is visible.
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
