package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

type toolLover struct{ calls int }

func (m *toolLover) Stream(_ context.Context, req Request, _ func(Delta)) Message {
	m.calls++
	last := req.Messages[len(req.Messages)-1]
	content := Content{{Type: "toolCall", ID: "c", Name: "noop", Arguments: map[string]any{}}}
	if last.Role == RoleUser && strings.Contains(last.Text(), "步数已经用完") {
		content = append(Content{{Type: "text", Text: "做到一半：表格已生成，图表还没画。"}}, content...)
	}
	return Message{Role: RoleAssistant, Content: content, StopReason: StopToolUse}
}

func TestOutOfTurnsWrapsUp(t *testing.T) {
	m := &toolLover{}
	noop := &Tool{Name: "noop", Execute: func(context.Context, json.RawMessage) (Result, error) { return Text("ok", nil) }}
	res := Run(context.Background(), RunOptions{Model: m, Tools: []*Tool{noop}, Prompt: "做个表", MaxTurns: 3})
	if m.calls != 4 {
		t.Fatalf("model calls = %d, want 3 turns + 1 wrap-up", m.calls)
	}
	if !strings.Contains(res.Text, "做到一半") {
		t.Fatalf("final text = %q", res.Text)
	}
	lastMsg := res.Messages[len(res.Messages)-1]
	if len(lastMsg.ToolCalls()) != 0 || lastMsg.StopReason != StopDone {
		t.Fatalf("wrap-up keeps tool calls or stop reason: %+v", lastMsg)
	}
}

// 回归：以前步数用完时整条回复的工具调用都被丢弃，模型只能告诉员工「回复『交付文件』我再发」。
func TestOutOfTurnsRunsWrapupTools(t *testing.T) {
	m := &scripted{turn: func(n int, req Request) Message {
		last := req.Messages[len(req.Messages)-1]
		if !strings.Contains(last.Text(), "步数已经用完") {
			return toolTurn("c", 10)
		}
		if !strings.Contains(last.Text(), "deliver") {
			t.Errorf("wrap-up note does not name the wrap-up tool: %q", last.Text())
		}
		return Message{Role: RoleAssistant, StopReason: StopToolUse, Content: Content{
			{Type: "text", Text: "表格已经发给你了，图表还没画。"},
			{Type: "toolCall", ID: "d", Name: "deliver", Arguments: map[string]any{}},
			{Type: "toolCall", ID: "n", Name: "noop", Arguments: map[string]any{}},
		}}
	}}
	delivered, nooped := 0, 0
	deliver := &Tool{Name: "deliver", Wrapup: true, Execute: func(context.Context, json.RawMessage) (Result, error) {
		delivered++
		return Text("已交付", nil)
	}}
	noop := &Tool{Name: "noop", Execute: func(context.Context, json.RawMessage) (Result, error) {
		nooped++
		return Text("ok", nil)
	}}
	res := Run(context.Background(), RunOptions{Model: m, Tools: []*Tool{noop, deliver}, Prompt: "做个表", MaxTurns: 2})
	if delivered != 1 || nooped != 2 {
		t.Fatalf("delivered %d, noop %d (want 1 and 2: only during the two normal turns)", delivered, nooped)
	}
	if res.Text != "表格已经发给你了，图表还没画。" || len(m.requests) != 3 {
		t.Fatalf("text = %q after %d model calls", res.Text, len(m.requests))
	}
	wrap := res.Messages[len(res.Messages)-2]
	if calls := wrap.ToolCalls(); len(calls) != 1 || calls[0].Name != "deliver" {
		t.Fatalf("wrap-up keeps %+v", calls)
	}
	if last := res.Messages[len(res.Messages)-1]; last.Role != RoleToolResult || last.ToolCallID != "d" {
		t.Fatalf("run ends with %+v", last)
	}
	if got := PrepareHistory(res.Messages); len(got) != len(res.Messages) {
		t.Fatalf("history drops %d messages", len(res.Messages)-len(got))
	}
}

type cachedModel struct{ calls int }

func (m *cachedModel) Stream(context.Context, Request, func(Delta)) Message {
	m.calls++
	u := &Usage{Input: 10, Output: 2, CacheRead: 100, CacheWrite: 5, TotalTokens: 117}
	if m.calls == 1 {
		return Message{
			Role: RoleAssistant, Usage: u, StopReason: StopToolUse,
			Content: Content{{Type: "toolCall", ID: "c", Name: "noop", Arguments: map[string]any{}}},
		}
	}
	return Message{Role: RoleAssistant, Usage: u, StopReason: StopDone, Content: Content{{Type: "text", Text: "好了"}}}
}

func TestRunUsageCountsCache(t *testing.T) {
	noop := &Tool{Name: "noop", Execute: func(context.Context, json.RawMessage) (Result, error) { return Text("ok", nil) }}
	res := Run(context.Background(), RunOptions{Model: &cachedModel{}, Tools: []*Tool{noop}, Prompt: "试试"})
	if u := res.Usage; u.Input != 20 || u.Output != 4 || u.CacheRead != 200 || u.CacheWrite != 10 || u.TotalTokens != 234 {
		t.Fatalf("usage = %+v", u)
	}
}

func TestToldToWrapUpNearTheEnd(t *testing.T) {
	m := &toolLover{}
	var stored []Message
	Run(context.Background(), RunOptions{
		Model: m, Tools: []*Tool{{Name: "noop", Execute: func(context.Context, json.RawMessage) (Result, error) { return Text("ok", nil) }}},
		Prompt: "做个表", MaxTurns: 12, OnMessage: func(msg Message) error { stored = append(stored, msg); return nil },
	})
	told := 0
	for i, msg := range stored {
		if msg.Role == RoleToolResult && strings.Contains(msg.ResultText(), "只剩 5 步") {
			told++
			if calls := strings.Count(roles(stored[:i]), RoleAssistant); calls != 7 {
				t.Fatalf("told after %d calls", calls)
			}
		}
	}
	if told != 1 {
		t.Fatalf("told %d times", told)
	}
}

func TestInboxJoinsBetweenSteps(t *testing.T) {
	m := &scripted{turn: func(n int, req Request) Message {
		if n <= 2 {
			return toolTurn("c", 10)
		}
		return doneTurn("好了")
	}}
	asked := 0
	var stored []Message
	Run(context.Background(), RunOptions{
		Model: m, Tools: []*Tool{noopTool}, Prompt: "做个表", MaxTurns: 3,
		OnMessage: func(msg Message) error { stored = append(stored, msg); return nil },
		Inbox: func() []string {
			asked++
			if asked == 1 {
				return []string{"对了，用表格"}
			}
			return nil
		},
	})
	// 仅在前两轮工具执行后检查收件箱；最终回复后及最后一轮不再检查。
	if asked != 2 {
		t.Fatalf("inbox asked %d times", asked)
	}
	if got := roles(stored); got != "user,assistant,toolResult,user,assistant,toolResult,assistant" {
		t.Fatalf("stored = %s", got)
	}
	second := m.requests[1].Messages
	if last := second[len(second)-1]; last.Role != RoleUser || last.Text() != "对了，用表格" {
		t.Fatalf("second request ends with %+v", last)
	}
}
