package conversations

import (
	"encoding/json"
	"math"

	"orvia/internal/actions"
	"orvia/internal/agent"
	"orvia/internal/files"
	"orvia/internal/platform/db/query"
	"orvia/internal/runs"
	"orvia/internal/timeline"
)

// record 是数据库里关于一个 run 的全部记录。
type record struct {
	run      query.Run
	merged   []query.Run
	messages []query.TimelineMessagesRow
	cards    []query.TimelineActionsRow
	files    []files.File
}

// items 生成这个 run 的条目，顺序和执行时推送的顺序一致。
func (r *record) items() ([]timeline.Item, error) {
	status := runs.Status(r.run.Status)
	switch {
	case status == runs.StatusQueued:
		return r.messageOnly(timeline.UserWaiting)
	case status == runs.StatusAborted && r.run.StartedAt == nil:
		return r.messageOnly(timeline.UserCancelled)
	case status == runs.StatusFailed && r.run.FinishedAt == nil:
		// 看不懂的飞书消息：只记下来，没有执行过。
		return r.messageOnly("")
	}

	id := r.run.ID
	first, err := timeline.NewUser(r.run, "", &id)
	if err != nil {
		return nil, err
	}
	out := []timeline.Item{first}
	mergedBefore := func(seq int32) error {
		for len(r.merged) > 0 && *r.merged[0].MergedAfterSeq < seq {
			item, err := timeline.NewUser(r.merged[0], "", &id)
			if err != nil {
				return err
			}
			out, r.merged = append(out, item), r.merged[1:]
		}
		return nil
	}
	for _, row := range r.messages {
		if err := mergedBefore(row.Seq); err != nil {
			return nil, err
		}
		m := agent.Message{Seq: int(row.Seq)}
		if err := json.Unmarshal(row.Data, &m); err != nil {
			return nil, err
		}
		switch row.Role {
		case agent.RoleCompaction:
			out = append(out, timeline.NewCompaction(id, m.ToolCallID).Finished(true, "", m.DurationMs))
		case agent.RoleAssistant:
			out = append(out, timeline.NewReply(id, m)...)
		case agent.RoleToolResult:
			output := ""
			if len(m.Content) > 0 {
				output = m.Content[0].Text
			}
			timeline.Finish(out, id, m.ToolCallID, !m.IsError, output, m.DurationMs)
		}
	}
	if err := mergedBefore(math.MaxInt32); err != nil {
		return nil, err
	}

	for _, row := range r.cards {
		c := actions.ConfirmState{ActionID: row.ID, Status: actions.Status(row.Status)}
		var shown actions.Shown
		if err := json.Unmarshal(row.Shown, &shown); err != nil {
			return nil, err
		}
		c.Title, c.Body = shown.Title, shown.Body
		if row.Detail != nil {
			c.Detail = *row.Detail
		}
		callID := ""
		if row.ToolCallID != nil {
			callID = *row.ToolCallID
		}
		out = timeline.AnchorConfirm(out, callID, timeline.NewConfirm(id, c))
	}
	if len(r.files) > 0 {
		out = append(out, timeline.NewFiles(id, r.files))
	}
	switch {
	case status == runs.StatusAborted:
		out = append(out, timeline.NewStopped(id))
	case r.run.UserError != nil:
		out = append(out, timeline.NewFailed(id, *r.run.UserError))
	}
	return out, nil
}

// messageOnly 用于没有 run 处理的消息：条目只有它自己。
func (r *record) messageOnly(status timeline.UserStatus) ([]timeline.Item, error) {
	item, err := timeline.NewUser(r.run, status, nil)
	return []timeline.Item{item}, err
}
