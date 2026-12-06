package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// toolLover calls a tool on every turn, even when asked to stop.
type toolLover struct{ calls int }

func (m *toolLover) Stream(_ context.Context, req Request, _ func(Delta)) Message {
	m.calls++
	last := req.Messages[len(req.Messages)-1]
	content := Content{{Type: "toolCall", ID: "c", Name: "noop", Arguments: map[string]any{}}}
	if last.Role == RoleUser && strings.Contains(last.Text(), "步骤已经用完") {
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

// cachedModel answers twice, reporting cached prompt tokens each time.
type cachedModel struct{ calls int }

func (m *cachedModel) Stream(context.Context, Request, func(Delta)) Message {
	m.calls++
	u := &Usage{Input: 10, Output: 2, CacheRead: 100, CacheWrite: 5, TotalTokens: 117}
	if m.calls == 1 {
		return Message{Role: RoleAssistant, Usage: u, StopReason: StopToolUse,
			Content: Content{{Type: "toolCall", ID: "c", Name: "noop", Arguments: map[string]any{}}}}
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
	Run(context.Background(), RunOptions{Model: m, Tools: []*Tool{{Name: "noop", Execute: func(context.Context, json.RawMessage) (Result, error) { return Text("ok", nil) }}},
		Prompt: "做个表", MaxTurns: 12, OnMessage: func(msg Message) { stored = append(stored, msg) }})
	told := 0
	for i, msg := range stored {
		if msg.Role == RoleToolResult && strings.Contains(msg.ResultText(), "只剩 5 步") {
			told++
			// After the 7th call: 5 left.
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
	// Calls a tool twice, then answers.
	m := &scripted{turn: func(n int, req Request) Message {
		if n <= 2 {
			return toolTurn("c", 10)
		}
		return doneTurn("好了")
	}}
	asked := 0
	var stored []Message
	Run(context.Background(), RunOptions{Model: m, Tools: []*Tool{noopTool}, Prompt: "做个表", MaxTurns: 3,
		OnMessage: func(msg Message) { stored = append(stored, msg) },
		Inbox: func() []string {
			asked++
			if asked == 1 {
				return []string{"对了，用表格"}
			}
			return nil
		}})
	// Asked after each of the two tool rounds; not after the answer, nor after the last turn.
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
