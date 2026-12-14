package events

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5"

	"orvia/internal/platform/db/query"
	"orvia/internal/platform/httpx"
	"orvia/internal/platform/notify"
)

type UIEvent struct {
	ID    int64           `json:"id"`
	Type  string          `json:"type"`
	RunID *string         `json:"runId"`
	Data  json.RawMessage `json:"data"`
	At    httpx.Time      `json:"at"`
}

// Emit 持久化事件并通知该对话的订阅者；传入事务可保证两步仅在事务提交时同时生效。
func Emit(ctx context.Context, db pgx.Tx, tenantID, conversationID string, runID *string, data Data) (int64, error) {
	raw, err := json.Marshal(data)
	if err != nil {
		return 0, err
	}
	q := query.New(db)
	if err := q.LockLiveStream(ctx, conversationID); err != nil {
		return 0, err
	}
	id, err := q.InsertEvent(ctx, query.InsertEventParams{TenantID: tenantID, ConversationID: conversationID, RunID: runID, Type: data.eventType(), Data: raw})
	if err != nil {
		return 0, err
	}
	return id, q.Notify(ctx, query.NotifyParams{Channel: notify.Conv, Payload: conversationID})
}

func After(ctx context.Context, q *query.Queries, tenantID, conversationID string, afterID int64) ([]UIEvent, error) {
	rows, err := q.EventsAfter(ctx, query.EventsAfterParams{TenantID: tenantID, ConversationID: conversationID, ID: afterID})
	if err != nil {
		return nil, err
	}
	out := make([]UIEvent, len(rows))
	for i, r := range rows {
		out[i] = UIEvent{ID: r.ID, Type: r.Type, RunID: r.RunID, Data: r.Data, At: httpx.Time{Time: r.CreatedAt}}
	}
	return out, nil
}
