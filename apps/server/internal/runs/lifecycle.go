package runs

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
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

// run 是一个 run，和处理它要用的会话、消息。
type run struct {
	query.Run
	conv query.Conversation
	// 开始时交给它的消息，至少有一条。机器人回复其中第一条。
	messages []query.UserMessage
	// 定时任务的 run 才有。
	task *taskInfo
}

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
		userID = &r.UserID
	}
	var audits []query.InsertAuditParams
	audit := func(tool string, argsOf map[string]any, output string, isError bool, ms *int32) error {
		args, err := json.Marshal(argsOf)
		if err != nil {
			return err
		}
		out := []rune(output)
		text := string(out[:min(len(out), 20_000)])
		audits = append(audits, query.InsertAuditParams{RunID: &r.ID, UserID: &r.UserID, AgentID: &r.AgentID, Tool: tool, Args: args, Output: &text, IsError: isError, DurationMs: ms})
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

// start 开始处理会话里最早的等待消息：建一个 run，连同这名成员等待的其他消息一起交给它。没有等待的消息时返回 nil。
func (w *Worker) start(ctx context.Context, convID, runID string) (*run, error) {
	// 不随停止取消：事务刚提交、这里还没收到结果时，停止的通知可能已经到了。
	ctx = context.WithoutCancel(ctx)
	var r *run
	err := db.Tx(ctx, w.Pool, func(tx pgx.Tx) error {
		q := query.New(tx)
		conv, err := q.LockConversation(ctx, convID)
		if err != nil {
			return err
		}
		first, err := q.NextMessage(ctx, convID)
		if db.NoRows(err) {
			return nil
		}
		if err != nil {
			return err
		}
		row, err := q.StartRun(ctx, query.StartRunParams{ID: runID, ConversationID: convID, AgentID: conv.AgentID, UserID: first.UserID})
		if err != nil {
			return err
		}
		list, err := accept(ctx, tx, row, &first.ID)
		if err != nil {
			return err
		}
		r = &run{Run: row, conv: conv, messages: list}
		return r.emit(ctx, tx, timeline.NewRun(row))
	})
	return r, err
}

// accept 把 r 的成员在会话里等待的消息都交给 r。要先锁住会话那一行，和停止一个接一个进行。
// first 是 r 要处理的第一条消息，回复途中追加时为 nil。
func accept(ctx context.Context, tx pgx.Tx, r query.Run, first *string) ([]query.UserMessage, error) {
	list, err := query.New(tx).AcceptMessages(ctx, query.AcceptMessagesParams{RunID: r.ID, ConversationID: r.ConversationID, UserID: r.UserID, First: first})
	if err != nil {
		return nil, err
	}
	slices.SortFunc(list, func(a, b query.UserMessage) int {
		return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), strings.Compare(a.ID, b.ID))
	})
	for _, m := range list {
		if err := timeline.EmitUser(ctx, tx, m, true); err != nil {
			return nil, err
		}
	}
	return list, nil
}

// acceptMore 接收回复途中同一成员新发来的消息。
func (w *Worker) acceptMore(ctx context.Context, r *run) []query.UserMessage {
	// 停止期间不再接收：run 可能马上被打断，等待的消息重启后照常处理。定时任务每次触发单独执行，也不接收。
	if w.stopping.Load() || r.task != nil {
		return nil
	}
	var list []query.UserMessage
	err := db.Tx(ctx, w.Pool, func(tx pgx.Tx) error {
		if _, err := query.New(tx).LockConversation(ctx, r.ConversationID); err != nil {
			return err
		}
		var err error
		list, err = accept(ctx, tx, r.Run, nil)
		return err
	})
	if err != nil {
		slog.Warn("accept new messages", "run", r.ID, "err", err)
		return nil
	}
	return list
}

// endLeftover 结束上次异常退出时留下的 run：已经拿到会话锁，说明没有进程在执行它。
func (w *Worker) endLeftover(ctx context.Context, convID string) error {
	row, err := w.q.RunningRun(ctx, convID)
	if db.NoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	r := &run{Run: row}
	if r.conv, err = w.q.Conversation(ctx, convID); err != nil {
		return err
	}
	if r.messages, err = w.q.MessagesOfRuns(ctx, []string{r.ID}); err != nil {
		return err
	}
	if r.task, err = w.taskInfo(ctx, r.conv); err != nil {
		return err
	}
	// 原执行的占位卡片 id 只在内存里，随进程丢了：飞书来源会另回一张卡片。
	return w.fail(ctx, r, w.platformSink(r), errInterrupted)
}

// fail 把 run 标为失败，并告诉员工原因；run 已经结束时什么都不做。
// sink 可以为 nil：网页来源的 run 被中断后，没有别的输出端。
func (w *Worker) fail(ctx context.Context, r *run, sink Sink, cause error) error {
	slog.Error("run failed", "run", r.ID, "err", cause)
	reason, message := cause.Error(), DefaultUserError
	if u, ok := models.IsUnavailable(cause); ok {
		message = u.Msg
	} else if u, ok := errors.AsType[*userError](cause); ok {
		message = u.msg
	}
	if sink != nil {
		if err := sink.Drain(ctx); err != nil {
			slog.Error("drain sink", "run", r.ID, "err", err)
		}
	}
	err := db.Tx(ctx, w.Pool, func(tx pgx.Tx) error {
		q := query.New(tx)
		// 先锁会话再改 run，和停止的顺序一样，否则两边会互相等待。
		if err := q.TouchConversation(ctx, r.ConversationID); err != nil {
			return err
		}
		row, err := q.FailRun(ctx, query.FailRunParams{ID: r.ID, Error: &reason, UserError: &message})
		if err != nil {
			return err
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
		return nil
	}
	if err != nil {
		return err
	}
	w.done(ctx, r, StatusFailed)
	return nil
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
		return w.fail(ctx, r, sink, err)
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
