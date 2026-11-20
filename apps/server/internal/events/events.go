// Package events is what the web UI shows for a conversation: user messages, streamed text, tool calls,
// confirmations, run ends. Rows in the events table replay history; a notification tells live viewers to read on.
// The global id orders events and is the SSE event id used to resume after a reconnect.
package events

import (
	"context"
	"encoding/json"

	"orvia/internal/platform/db/query"
	"orvia/internal/platform/httpx"
	"orvia/internal/platform/notify"
)

// UIEvent is one event as stored and as sent over SSE.
type UIEvent struct {
	ID    int64           `json:"id"`
	Type  string          `json:"type"`
	RunID *string         `json:"runId"`
	Data  json.RawMessage `json:"data"`
	At    httpx.Time      `json:"at"`
}

// Emit stores an event and tells listeners of the conversation. Pass a transaction to do both only if it commits.
func Emit(ctx context.Context, db query.DBTX, tenantID, conversationID string, runID *string, typ string, data any) (int64, error) {
	raw, err := json.Marshal(data)
	if err != nil {
		return 0, err
	}
	q := query.New(db)
	id, err := q.InsertEvent(ctx, query.InsertEventParams{TenantID: tenantID, ConversationID: conversationID, RunID: runID, Type: typ, Data: raw})
	if err != nil {
		return 0, err
	}
	return id, q.Notify(ctx, query.NotifyParams{Channel: notify.Conv, Payload: conversationID})
}

// After are the stored events of a conversation after an id, oldest first.
func After(ctx context.Context, q *query.Queries, conversationID string, afterID int64) ([]UIEvent, error) {
	rows, err := q.EventsAfter(ctx, query.EventsAfterParams{ConversationID: conversationID, ID: afterID})
	if err != nil {
		return nil, err
	}
	out := make([]UIEvent, len(rows))
	for i, r := range rows {
		out[i] = UIEvent{ID: r.ID, Type: r.Type, RunID: r.RunID, Data: r.Data, At: httpx.Time{Time: r.CreatedAt}}
	}
	return out, nil
}
