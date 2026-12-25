package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"orvia/internal/platform/tooldesc"
)

func TestToolContextAndProviderPayloads(t *testing.T) {
	tool := &Tool{Name: "echo", Execute: func(ctx context.Context, _ json.RawMessage) (Result, error) { return Text(ToolCallID(ctx), nil) }}
	msg := Message{Role: RoleAssistant, Content: Content{{Type: "toolCall", ID: "call-1", Name: "echo", Meta: ToolMeta{Label: "private-label"}, Arguments: map[string]any{}}}}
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

func TestCallsCarryWhatPeopleSee(t *testing.T) {
	connector := "id"
	tools := map[string]*Tool{
		"crm__find": {Name: "crm__find", Label: "CRM · 查客户", Kind: tooldesc.KindSearch, Summary: tooldesc.Arg("q"), ConnectorID: &connector},
		"plain":     {Name: "plain", Label: "当前时间"},
	}
	content := Content{
		{Type: "text", Text: "查一下"},
		{Type: "toolCall", Name: "crm__find", Arguments: map[string]any{"q": strings.Repeat("字", maxSummary+1)}},
		{Type: "toolCall", Name: "plain", Arguments: map[string]any{"q": "x"}},
		{Type: "toolCall", Name: "made_up"},
		{Type: BlockServerToolCall, Name: "web_search", Arguments: map[string]any{"query": "天气"}},
	}
	describe(content, tools)
	for i, want := range []ToolMeta{
		{},
		{Label: "CRM · 查客户", Kind: tooldesc.KindSearch, Summary: strings.Repeat("字", maxSummary) + "…", ConnectorID: &connector},
		{Label: "当前时间"},
		{Label: "made_up"},
		{Label: "联网搜索", Kind: tooldesc.KindRead, Summary: "天气"},
	} {
		if content[i].Meta != want {
			t.Errorf("%d: %+v", i, content[i].Meta)
		}
	}
	if raw, _ := json.Marshal(content[1].Meta); strings.Contains(string(raw), "connector") {
		t.Errorf("the connector is stored in the message: %s", raw)
	}
}
