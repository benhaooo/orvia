package conversations

import (
	"encoding/json"
	"math"

	"orvia/internal/actions"
	"orvia/internal/agent"
	"orvia/internal/chat"
	"orvia/internal/files"
	"orvia/internal/platform/db/query"
	"orvia/internal/timeline"
)

// record 是数据库里关于一个 run 的全部记录。
type record struct {
	run query.Run
	// 交给它的员工消息。
	asked    []query.UserMessage
	messages []query.TimelineMessagesRow
	cards    []query.TimelineActionsRow
	files    []files.File
}

// items 生成这个 run 的条目，顺序和执行时推送的顺序一致。
func (r *record) items() ([]timeline.Item, error) {
	id := r.run.ID
	var out []timeline.Item
	// askedBefore 放入序号为 seq 的内容写下之前，就已经交给 run 的员工消息。
	askedBefore := func(seq int32) error {
		for len(r.asked) > 0 && *r.asked[0].AfterSeq < seq {
			item, err := timeline.NewUser(r.asked[0])
			if err != nil {
				return err
			}
			out, r.asked = append(out, item), r.asked[1:]
		}
		return nil
	}
	for _, row := range r.messages {
		if err := askedBefore(row.Seq); err != nil {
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
	if err := askedBefore(math.MaxInt32); err != nil {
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
	case chat.RunStatus(r.run.Status) == chat.RunAborted:
		out = append(out, timeline.NewStopped(id))
	case r.run.UserError != nil:
		out = append(out, timeline.NewFailed(id, *r.run.UserError))
	}
	return out, nil
}
