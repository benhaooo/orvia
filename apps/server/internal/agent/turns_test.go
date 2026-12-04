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
