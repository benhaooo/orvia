package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestToolContextAndProviderPayloads(t *testing.T) {
	tool := &Tool{Name: "echo", Execute: func(ctx context.Context, _ json.RawMessage) (Result, error) { return Text(ToolCallID(ctx), nil) }}
	msg := Message{Role: RoleAssistant, Content: Content{{Type: "toolCall", ID: "call-1", Name: "echo", Meta: &ToolMeta{Label: "private-label"}, Arguments: map[string]any{}}}}
	results := execute(t.Context(), msg.Content, map[string]*Tool{"echo": tool}, func(Event) {})
	if results[0].Text() != "call-1" {
		t.Fatal(results)
	}
	msgs := []Message{UserMessage("hello"), msg, results[0]}
	for _, wire := range []any{(&anthropicModel{}).convert(msgs), (&googleModel{}).convert(msgs), (&openaiModel{}).convert(Request{Messages: msgs})} {
		raw, err := json.Marshal(wire)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), "private-label") || !strings.Contains(string(raw), "echo") {
			t.Fatal(string(raw))
		}
	}
}
