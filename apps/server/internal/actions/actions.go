// Package actions makes side effects wait for the requester's confirmation. The worker shows the request (a Feishu
// card or a web event) and waits; the decision arrives at a gateway (card button or web API) and is recorded in
// pending_actions, where the waiting worker picks it up.
package actions

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"time"

	"orvia/internal/feishu"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
)

const (
	confirmTimeout = 10 * time.Minute
	pollInterval   = time.Second
)

// Presenter shows a confirmation (a Feishu card, the web) and keeps it up to date as its status changes.
type Presenter interface {
	Show(ctx context.Context, s feishu.ConfirmState) error
	Update(ctx context.Context, s feishu.ConfirmState) error
}

// Shown is what the requester sees.
type Shown struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

// Request is one side effect waiting for confirmation.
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
	q *query.Queries

	mu   sync.Mutex
	live map[string]live
}

type live struct {
	present Presenter
	shown   Shown
}

func New(pool *db.Pool) *Service { return &Service{q: query.New(pool), live: map[string]live{}} }

// Request shows a confirmation and waits for the decision (or the timeout, or ctx ending): confirmed, cancelled
// or expired.
func (s *Service) Request(ctx context.Context, r Request) (id, decision string, err error) {
	payload := map[string]any{}
	for k, v := range r.Payload {
		payload[k] = v
	}
	payload["shown"] = r.Shown
	raw, _ := json.Marshal(payload)
	id, err = s.q.CreatePendingAction(ctx, query.CreatePendingActionParams{TenantID: r.TenantID, RunID: &r.RunID, UserID: r.UserID, Kind: r.Kind, Payload: raw})
	if err != nil {
		return "", "", err
	}
	state := func(status string) feishu.ConfirmState {
		return feishu.ConfirmState{ActionID: id, Title: r.Shown.Title, Body: r.Shown.Body, Status: status}
	}
	s.mu.Lock()
	s.live[id] = live{r.Present, r.Shown}
	s.mu.Unlock()
	if err := r.Present.Show(ctx, state("pending")); err != nil {
		slog.Warn("show confirmation", "err", err)
	}

	bg := context.WithoutCancel(ctx)
	deadline := time.Now().Add(confirmTimeout)
	t := time.NewTicker(pollInterval)
	defer t.Stop()
	for time.Now().Before(deadline) && ctx.Err() == nil {
		select {
		case <-t.C:
		case <-ctx.Done():
		}
		cur, err := s.q.PendingAction(bg, id)
		if err != nil {
			return id, "", err
		}
		if cur.Status != "pending" {
			_ = r.Present.Update(bg, state(cur.Status))
			return id, cur.Status, nil
		}
	}
	end := "expired"
	if ctx.Err() != nil {
		end = "cancelled"
	}
	n, err := s.q.DecidePendingAction(bg, query.DecidePendingActionParams{ID: id, Status: end})
	if err != nil {
		return id, "", err
	}
	cur, err := s.q.PendingAction(bg, id)
	if err != nil {
		return id, "", err
	}
	if n > 0 || cur.Status != "confirmed" {
		_ = r.Present.Update(bg, state(cur.Status))
	}
	return id, cur.Status, nil
}

// Finish records how a confirmed action went and shows it.
func (s *Service) Finish(ctx context.Context, id, status, detail string) {
	if err := s.q.SetPendingActionStatus(ctx, query.SetPendingActionStatusParams{ID: id, Status: status}); err != nil {
		slog.Warn("finish action", "err", err)
	}
	s.mu.Lock()
	l, ok := s.live[id]
	delete(s.live, id)
	s.mu.Unlock()
	if ok {
		if err := l.present.Update(ctx, feishu.ConfirmState{ActionID: id, Title: l.shown.Title, Body: l.shown.Body, Status: status, Detail: detail}); err != nil {
			slog.Warn("update confirmation", "err", err)
		}
	}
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

func (s *Service) record(ctx context.Context, actionID, decision string) (bool, error) {
	n, err := s.q.DecidePendingAction(ctx, query.DecidePendingActionParams{ID: actionID, Status: decision})
	return n > 0, err
}
