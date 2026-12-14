package runs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"

	"orvia/internal/agent"
	"orvia/internal/events"
	"orvia/internal/files"
	"orvia/internal/models"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
	"orvia/internal/platform/notify"
)

const DefaultUserError = "这次回复失败了，请稍后再试。"

// userError 的 msg 可以直接给员工看。
type userError struct{ msg string }

func (e *userError) Error() string { return e.msg }

func (w *Worker) history(ctx context.Context, convID string) ([]agent.Message, int, error) {
	// 只加载续接运行所需的最小历史：最新一条压缩记录、它保留的消息及之后的新消息。
	from := 0
	if row, err := w.q.LatestCompaction(ctx, convID); err == nil {
		var m agent.Message
		if err := json.Unmarshal(row.Data, &m); err != nil {
			return nil, 0, err
		}
		from = int(row.Seq)
		if m.KeepFrom > 0 {
			from = m.KeepFrom
		}
	} else if !db.NoRows(err) {
		return nil, 0, err
	}
	rows, err := w.q.ConversationMessagesFrom(ctx, query.ConversationMessagesFromParams{ConversationID: convID, FromSeq: int32(from)})
	if err != nil {
		return nil, 0, err
	}
	out := make([]agent.Message, 0, len(rows))
	seq := 0
	for _, r := range rows {
		var m agent.Message
		if err := json.Unmarshal(r.Data, &m); err != nil {
			return nil, 0, err
		}
		m.Seq = int(r.Seq)
		out = append(out, m)
		seq = int(r.Seq)
	}
	return agent.LoadHistory(out), seq, nil
}

func (w *Worker) activity(ctx context.Context, r *run, data map[string]any) {
	data["runId"] = r.ID
	data["userId"] = r.UserID
	data["at"] = time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	raw, _ := json.Marshal(data)
	if err := w.Notify.Publish(ctx, w.Pool, notify.Activity, r.TenantID+"|"+string(raw)); err != nil {
		slog.Debug("activity", "err", err)
	}
}

func (w *Worker) recordMessage(ctx context.Context, r *run, m agent.Message, describe Describe) error {
	var userID *string
	if m.Role == agent.RoleUser {
		userID = r.UserID
	}
	if m.Role == agent.RoleAssistant {
		for i := range m.Content {
			b := &m.Content[i]
			if b.Type == "toolCall" {
				info := describe(b.Name)
				b.Meta = &agent.ToolMeta{Label: info.Label, Kind: info.Desc.Kind, Summary: info.Desc.SummaryOf(b.Arguments)}
			}
		}
	}
	data, err := json.Marshal(m.Stored())
	if err != nil {
		return err
	}
	msg := query.InsertMessageParams{TenantID: r.TenantID, ConversationID: r.ConversationID, RunID: &r.ID, Seq: int32(m.Seq), Role: m.Role, UserID: userID, Data: data}
	if m.Role != agent.RoleToolResult {
		return w.q.InsertMessage(ctx, msg)
	}
	args, err := json.Marshal(m.ToolArgs)
	if err != nil {
		return err
	}
	output := []rune(m.Content[0].Text)
	out := string(output[:min(len(output), 20_000)])
	ms := int32(m.DurationMs)
	return db.Tx(ctx, w.Pool, func(tx pgx.Tx) error {
		q := query.New(tx)
		if err := q.InsertMessage(ctx, msg); err != nil {
			return err
		}
		return q.InsertAudit(ctx, query.InsertAuditParams{TenantID: r.TenantID, RunID: &r.ID, UserID: r.UserID, AgentID: &r.AgentID, Tool: m.ToolName, Args: args, Output: &out, IsError: m.IsError, DurationMs: &ms})
	})
}

func (w *Worker) rewriteMessage(ctx context.Context, r *run, m agent.Message) error {
	data, err := json.Marshal(m.Stored())
	if err != nil {
		return err
	}
	n, err := w.q.UpdateMessageData(ctx, query.UpdateMessageDataParams{ConversationID: r.ConversationID, Seq: int32(m.Seq), Data: data})
	if err == nil && n != 1 {
		return fmt.Errorf("rewrite message %d: affected %d rows", m.Seq, n)
	}
	return err
}

func (r *run) emit(ctx context.Context, tx pgx.Tx, data events.Data) error {
	_, err := events.Emit(ctx, tx, r.TenantID, r.ConversationID, &r.ID, data)
	return err
}

func (w *Worker) start(ctx context.Context, r *run) (bool, error) {
	var n int64
	err := db.Tx(ctx, w.Pool, func(tx pgx.Tx) error {
		var err error
		n, err = query.New(tx).StartRun(ctx, r.ID)
		if err != nil || n == 0 {
			return err
		}
		return r.emit(ctx, tx, events.RunStartData{})
	})
	return n == 1 && err == nil, err
}

func (w *Worker) fail(ctx context.Context, r *run, cause, message string) (bool, error) {
	var n int64
	err := db.Tx(ctx, w.Pool, func(tx pgx.Tx) error {
		var err error
		n, err = query.New(tx).FailRun(ctx, query.FailRunParams{ID: r.ID, Error: &cause, UserError: &message})
		if err != nil || n == 0 {
			return err
		}
		if err := query.New(tx).TouchConversation(ctx, r.ConversationID); err != nil {
			return err
		}
		return r.emit(ctx, tx, events.RunEndData{Error: message})
	})
	return n == 1 && err == nil, err
}

func (w *Worker) failEarly(ctx context.Context, r *run, sink Sink, cause error) error {
	slog.Error("run failed", "run", r.ID, "err", cause)
	msg := DefaultUserError
	if u, ok := models.IsUnavailable(cause); ok {
		msg = u.Msg
	} else if u, ok := errors.AsType[*userError](cause); ok {
		msg = u.msg
	}
	if sink != nil {
		if err := sink.Drain(ctx); err != nil {
			slog.Error("drain run events", "run", r.ID, "err", err)
		}
	}
	changed, err := w.fail(ctx, r, cause.Error(), msg)
	if err != nil || !changed {
		return err
	}
	w.deliver(ctx, r, sink, StatusFailed, End{Error: msg})
	return nil
}

func (w *Worker) interrupted(ctx context.Context, r *run) error {
	const msg = "处理到一半服务重启了，请再发一次。"
	changed, err := w.fail(ctx, r, "interrupted", msg)
	if err != nil || !changed {
		return err
	}
	var sink Sink
	if r.Source.Type == SourceFeishu {
		sink = NewFeishuSink(w.Feishu, r.Source.AppID, r.Source.MessageID)
	}
	w.deliver(ctx, r, sink, StatusFailed, End{Error: msg})
	return nil
}

func (w *Worker) finish(ctx context.Context, r *run, sink Sink, res agent.RunResult, delivered []files.File) error {
	status := StatusSucceeded
	end := End{Text: res.Text, Aborted: res.Aborted, Usage: &res.Usage, Files: delivered}
	var cause *string
	switch {
	case res.Aborted:
		status = StatusAborted
	case res.Error != "":
		status = StatusFailed
		cause = &res.Error
		end.Error = DefaultUserError
		slog.Error("run failed", "run", r.ID, "err", res.Error)
	}
	if err := sink.Drain(ctx); err != nil {
		return w.failEarly(ctx, r, sink, err)
	}
	usage, err := json.Marshal(res.Usage)
	if err != nil {
		return err
	}
	err = db.Tx(ctx, w.Pool, func(tx pgx.Tx) error {
		q := query.New(tx)
		n, err := q.FinishRun(ctx, query.FinishRunParams{ID: r.ID, Status: string(status), Error: cause, Usage: usage, UserError: db.NilIfEmpty(end.Error)})
		if err != nil {
			return err
		}
		if n != 1 {
			return fmt.Errorf("finish run %s: affected %d rows", r.ID, n)
		}
		if err := q.TouchConversation(ctx, r.ConversationID); err != nil {
			return err
		}
		if len(end.Files) > 0 {
			ids := make([]string, len(end.Files))
			for i, f := range end.Files {
				ids[i] = f.ID
			}
			n, err := q.DeliverRunFiles(ctx, query.DeliverRunFilesParams{TenantID: r.TenantID, ConversationID: r.ConversationID, RunID: &r.ID, Ids: ids})
			if err != nil {
				return err
			}
			if n != int64(len(ids)) {
				return fmt.Errorf("deliver run files: updated %d of %d", n, len(ids))
			}

			if err := r.emit(ctx, tx, events.FilesData{Files: end.Files}); err != nil {
				return err
			}
		}
		return r.emit(ctx, tx, events.RunEndData{Error: end.Error, Aborted: end.Aborted, Usage: end.Usage})
	})
	if err != nil {
		return err
	}
	w.deliver(ctx, r, sink, status, end)
	slog.Info("run finished", "run", r.ID, "status", status, "tokens", res.Usage.TotalTokens)
	return nil
}

func (w *Worker) deliver(ctx context.Context, r *run, sink Sink, status Status, end End) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	if sink != nil {
		sink.Finish(ctx, end)
	}
	w.activity(ctx, r, map[string]any{"type": "done", "status": status})
}
