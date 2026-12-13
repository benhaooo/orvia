// events 管理 Web UI 中展示的对话事件流：用户消息、流式文本、工具调用、确认卡片与运行结束。
// events 表中的记录用于历史回放，通知负责唤醒在线客户端继续拉取；全局自增 id 决定事件顺序，并作为 SSE 断线重连的断点 ID。
package events

import (
	"context"
	"encoding/json"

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
func Emit(ctx context.Context, db query.DBTX, tenantID, conversationID string, runID *string, data Data) (int64, error) {
	raw, err := json.Marshal(data)
	if err != nil {
		return 0, err
	}
	q := query.New(db)
	id, err := q.InsertEvent(ctx, query.InsertEventParams{TenantID: tenantID, ConversationID: conversationID, RunID: runID, Type: data.eventType(), Data: raw})
	if err != nil {
		return 0, err
	}
	return id, q.Notify(ctx, query.NotifyParams{Channel: notify.Conv, Payload: conversationID})
}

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
