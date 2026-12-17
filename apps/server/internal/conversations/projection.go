package conversations

import (
	"encoding/json"
	"fmt"

	"orvia/internal/agent"
	"orvia/internal/events"
	"orvia/internal/files"
	"orvia/internal/platform/db/query"
	"orvia/internal/platform/httpx"
	"orvia/internal/runs"
	"orvia/internal/tools"
)

type anchoredCard struct {
	callID *string
	card   confirmItem
}

type runProjection struct {
	id      string
	merged  []query.Run
	rows    []query.TimelineMessagesRow
	tools   map[string]*toolItem
	items   []TimelineItem
	cards   []anchoredCard
	files   []files.File
	lastSeq int32
}

func (p *runProjection) user(r query.Run) error {
	var src runs.Source
	if err := json.Unmarshal(r.Source, &src); err != nil {
		return err
	}
	p.items = append(p.items, userItem{itemBase{"user", "user-" + r.ID}, r.ID, httpx.Time{Time: r.CreatedAt}, src.User(r.Prompt, r.UserID)})
	return nil
}

func (p *runProjection) mergeThrough(seq int32) error {
	for len(p.merged) > 0 {
		next := p.merged[0]
		if next.MergedAfterSeq != nil && *next.MergedAfterSeq > seq {
			break
		}
		if err := p.user(next); err != nil {
			return err
		}
		p.merged = p.merged[1:]
	}
	return nil
}

func (p *runProjection) messages(r query.Run) error {
	if err := p.user(r); err != nil {
		return err
	}
	if err := p.mergeThrough(0); err != nil {
		return err
	}
	for _, row := range p.rows {
		if err := p.mergeThrough(row.Seq - 1); err != nil {
			return err
		}
		var m agent.Message
		if err := json.Unmarshal(row.Data, &m); err != nil {
			return err
		}
		p.lastSeq = row.Seq
		switch row.Role {
		case agent.RoleCompaction:
			t := p.tool(m.ToolCallID, "compact", nil, agent.ToolMeta{Label: "整理上下文"})
			t.complete(true, "", m.DurationMs)
		case agent.RoleAssistant:
			for i, b := range m.Content {
				switch b.Type {
				case "text":
					if b.Text != "" {
						p.items = append(p.items, &assistantItem{itemBase{"assistant", fmt.Sprintf("message-%s-%d-%d", r.ID, row.Seq, i)}, r.ID, b.Text, row.Seq})
					}
				case "toolCall", agent.BlockServerToolCall:
					meta := agent.ToolMeta{Label: tools.Label(b.Name)}
					if b.Meta != nil {
						meta = *b.Meta
					}
					p.tool(b.ID, b.Name, b.Arguments, meta)
				case agent.BlockServerToolResult:
					if t := p.tools[b.ID]; t != nil {
						t.complete(!b.IsError, b.Text, 0)
					}
				}
			}
		case agent.RoleToolResult:
			if t := p.tools[m.ToolCallID]; t != nil {
				output := ""
				if len(m.Content) > 0 {
					output = m.Content[0].Text
				}
				t.complete(!m.IsError, output, m.DurationMs)
			}
		}
		if err := p.mergeThrough(row.Seq); err != nil {
			return err
		}
	}
	for _, m := range p.merged {
		if err := p.user(m); err != nil {
			return err
		}
	}
	return nil
}

func (p *runProjection) tool(id, name string, args map[string]any, meta agent.ToolMeta) *toolItem {
	t := &toolItem{itemBase: itemBase{"tool", "tool-" + p.id + "-" + id}, RunID: p.id, ID: id, Name: name, Args: args, Label: meta.Label, ToolKind: meta.Kind, Summary: meta.Summary}
	p.tools[id] = t
	p.items = append(p.items, t)
	return t
}

func (t *toolItem) complete(ok bool, output string, ms int64) {
	chars := []rune(output)
	t.Done = true
	t.toolResult = &toolResult{ok, string(chars[:min(len(chars), 4000)]), ms}
}

func (p *runProjection) applyLive(e query.LiveEventsForRunsRow) error {
	switch e.Type {
	case "text":
		var data events.TextData
		if err := json.Unmarshal(e.Data, &data); err != nil {
			return err
		}
		if int32(data.Seq) <= p.lastSeq {
			return nil
		}
		if len(p.items) > 0 {
			if last, ok := p.items[len(p.items)-1].(*assistantItem); ok && last.PersistedSeq == 0 {
				last.Text += data.Delta
				return nil
			}
		}
		p.items = append(p.items, &assistantItem{itemBase{"assistant", fmt.Sprintf("e%d", e.ID)}, p.id, data.Delta, 0})
	case "tool_start":
		var data events.ToolStartData
		if err := json.Unmarshal(e.Data, &data); err != nil {
			return err
		}
		if data.Seq > int(p.lastSeq) && p.tools[data.ID] == nil {
			p.tool(data.ID, data.Name, data.Args, agent.ToolMeta{Label: data.Label, Kind: data.Kind, Summary: data.Summary})
		}

	}
	return nil
}

func (p *runProjection) finish(r query.Run) []TimelineItem {
	status := runs.Status(r.Status)
	cards := map[string][]confirmItem{}
	var tail []TimelineItem
	for _, c := range p.cards {
		if c.callID != nil && p.tools[*c.callID] != nil {
			cards[*c.callID] = append(cards[*c.callID], c.card)
		} else {
			tail = append(tail, c.card)
		}
	}
	out := make([]TimelineItem, 0, len(p.items)+len(p.cards)+2)
	for _, it := range p.items {
		out = append(out, it)
		if t, ok := it.(*toolItem); ok {
			if status != runs.StatusRunning && !t.Done {
				t.complete(false, "已中断", 0)
			}
			for _, card := range cards[t.ID] {
				out = append(out, card)
			}
		}
	}
	out = append(out, tail...)
	if len(p.files) > 0 {
		out = append(out, filesItem{itemBase{"files", "files-" + r.ID}, r.ID, p.files})
	}
	notice := itemBase{"notice", "notice-" + r.ID}
	switch status {
	case runs.StatusQueued, runs.StatusRunning, runs.StatusSucceeded, runs.StatusMerged:
		return out
	case runs.StatusAborted:
		out = append(out, noticeItem{notice, "info", "已停止"})
	case runs.StatusFailed:
		if r.Error != nil && *r.Error == "unsupported message" {
			break
		}
		msg := runs.DefaultUserError
		if r.UserError != nil && *r.UserError != "" {
			msg = *r.UserError
		}
		out = append(out, noticeItem{notice, "error", msg})
	}
	return out
}
