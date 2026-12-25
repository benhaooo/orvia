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
	"orvia/internal/files"
	"orvia/internal/models"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
	"orvia/internal/platform/notify"
	"orvia/internal/timeline"
)

const DefaultUserError = "这次回复失败了，请稍后再试。"

// userError 的 msg 可以直接给员工看。
type userError struct{ msg string }

func (e *userError) Error() string { return e.msg }

var errInterrupted = &userError{msg: "处理到一半服务重启了，请再发一次。"}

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
	if err := w.Notify.Publish(ctx, w.Pool, notify.Activity, string(raw)); err != nil {
		slog.Debug("activity", "err", err)
	}
}

func (w *Worker) recordMessage(ctx context.Context, r *run, m agent.Message, describe Describe) error {
	var userID *string
	if m.Role == agent.RoleUser {
		userID = r.UserID
	}
	var audits []query.InsertAuditParams
	audit := func(tool string, argsOf map[string]any, output string, isError bool, ms *int32) error {
		args, err := json.Marshal(argsOf)
		if err != nil {
			return err
		}
		out := []rune(output)
		text := string(out[:min(len(out), 20_000)])
		audits = append(audits, query.InsertAuditParams{RunID: &r.ID, UserID: r.UserID, AgentID: &r.AgentID, Tool: tool, Args: args, Output: &text, IsError: isError, DurationMs: ms})
		return nil
	}
	switch m.Role {
	case agent.RoleAssistant:
		calls := map[string]map[string]any{}
		for i := range m.Content {
			b := &m.Content[i]
			switch b.Type {
			case "toolCall", agent.BlockServerToolCall:
				meta := describe(b.Name).meta(b.Arguments)
				b.Meta = &meta
				calls[b.ID] = b.Arguments
			case agent.BlockServerToolResult:
				// 服务端搜索没有单独的工具结果消息，在这里记审计。
				if err := audit(b.Name, calls[b.ID], b.Text, b.IsError, nil); err != nil {
					return err
				}
			}
		}
	case agent.RoleToolResult:
		ms := int32(m.DurationMs)
		if err := audit(m.ToolName, m.ToolArgs, m.Content[0].Text, m.IsError, &ms); err != nil {
			return err
		}
	}
	data, err := json.Marshal(m.Stored())
	if err != nil {
		return err
	}
	msg := query.InsertMessageParams{ConversationID: r.ConversationID, RunID: &r.ID, Seq: int32(m.Seq), Role: m.Role, UserID: userID, Data: data}
	if len(audits) == 0 {
		return w.q.InsertMessage(ctx, msg)
	}
	return db.Tx(ctx, w.Pool, func(tx pgx.Tx) error {
		q := query.New(tx)
		if err := q.InsertMessage(ctx, msg); err != nil {
			return err
		}
		for _, a := range audits {
			if err := q.InsertAudit(ctx, a); err != nil {
				return err
			}
		}
		return nil
	})
}

func (w *Worker) pruneImages(ctx context.Context, r *run, beforeSeq int) error {
	n, err := w.q.AdvanceImagePrunedBefore(ctx, query.AdvanceImagePrunedBeforeParams{ID: r.ConversationID, BeforeSeq: int32(beforeSeq)})
	if err == nil && n != 1 {
		return fmt.Errorf("advance image watermark of conversation %s: affected %d rows", r.ConversationID, n)
	}
	return err
}

func (r *run) emit(ctx context.Context, tx pgx.Tx, pushes ...timeline.Push) error {
	return timeline.Emit(ctx, tx, r.ConversationID, &r.ID, pushes...)
}

// start 返回 false 表示这个 run 已不再排队。
func (w *Worker) start(ctx context.Context, r *run) (bool, error) {
	err := db.Tx(ctx, w.Pool, func(tx pgx.Tx) error {
		q := query.New(tx)
		if err := q.LockConversationRow(ctx, r.ConversationID); err != nil {
			return err
		}
		row, err := q.StartRun(ctx, r.ID)
		if err != nil {
			return err
		}
		if err := timeline.EmitUser(ctx, tx, row, "", &row.ID); err != nil {
			return err
		}
		return r.emit(ctx, tx, timeline.NewRun(row))
	})
	if db.NoRows(err) {
		return false, nil
	}
	return err == nil, err
}

// sink 可以为 nil（失败时还没有输出端，或网页来源被中断）。
func (w *Worker) fail(ctx context.Context, r *run, sink Sink, cause, message string) (bool, error) {
	err := db.Tx(ctx, w.Pool, func(tx pgx.Tx) error {
		q := query.New(tx)
		// 先锁会话再改 run，和停止的顺序一样，否则两边会互相等待。
		if err := q.TouchConversation(ctx, r.ConversationID); err != nil {
			return err
		}
		row, err := q.FailRun(ctx, query.FailRunParams{ID: r.ID, Error: &cause, UserError: &message})
		if err != nil {
			return err
		}
		if row.StartedAt == nil {
			// 还没开始就失败了：消息不再等待。
			if err := timeline.EmitUser(ctx, tx, row, "", &row.ID); err != nil {
				return err
			}
		}
		if err := r.emit(ctx, tx, timeline.Put{Item: timeline.NewFailed(r.ID, message)}, timeline.NewRun(row)); err != nil {
			return err
		}
		if sink == nil {
			return nil
		}
		return sink.Finish(ctx, tx, End{Error: message})
	})
	if db.NoRows(err) {
		return false, nil
	}
	return err == nil, err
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
			slog.Error("drain sink", "run", r.ID, "err", err)
		}
	}
	changed, err := w.fail(ctx, r, sink, cause.Error(), msg)
	if err != nil || !changed {
		return err
	}
	w.done(ctx, r, StatusFailed)
	return nil
}

func (w *Worker) interrupted(ctx context.Context, r *run) error {
	var task *taskInfo
	if r.Source.Type == SourceScheduled {
		task = w.taskInfo(ctx, r.Source.TaskID)
	}
	// 原执行的占位卡片 id 只在内存里，随进程丢了：飞书来源会另回一张卡片。
	return w.failEarly(ctx, r, w.platformSink(r, task), errInterrupted)
}

func (w *Worker) finish(ctx context.Context, r *run, sink Sink, res agent.RunResult, delivered []files.File) error {
	status := StatusSucceeded
	end := End{Text: res.Text, Aborted: res.Aborted, Files: delivered}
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
		row, err := q.FinishRun(ctx, query.FinishRunParams{ID: r.ID, Status: string(status), Error: cause, Usage: usage, UserError: db.NilIfEmpty(end.Error)})
		if err != nil {
			return fmt.Errorf("finish run %s: %w", r.ID, err)
		}
		var pushes []timeline.Push
		if err := q.TouchConversation(ctx, r.ConversationID); err != nil {
			return err
		}
		if len(end.Files) > 0 {
			ids := make([]string, len(end.Files))
			for i, f := range end.Files {
				ids[i] = f.ID
			}
			n, err := q.DeliverRunFiles(ctx, query.DeliverRunFilesParams{ConversationID: r.ConversationID, RunID: &r.ID, Ids: ids})
			if err != nil {
				return err
			}
			if n != int64(len(ids)) {
				return fmt.Errorf("deliver run files: updated %d of %d", n, len(ids))
			}
			pushes = append(pushes, timeline.Put{Item: timeline.NewFiles(r.ID, end.Files)})
		}
		switch {
		case end.Aborted:
			pushes = append(pushes, timeline.Put{Item: timeline.NewStopped(r.ID)})
		case end.Error != "":
			pushes = append(pushes, timeline.Put{Item: timeline.NewFailed(r.ID, end.Error)})
		}
		if err := r.emit(ctx, tx, append(pushes, timeline.NewRun(row))...); err != nil {
			return err
		}
		return sink.Finish(ctx, tx, end)
	})
	if err != nil {
		return err
	}
	w.done(ctx, r, status)
	slog.Info("run finished", "run", r.ID, "status", status, "tokens", res.Usage.TotalTokens)
	return nil
}

func (w *Worker) done(ctx context.Context, r *run, status Status) {
	w.activity(ctx, r, map[string]any{"type": "done", "status": status})
}
