package agent

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAnthropicWebSearch(t *testing.T) {
	f := &fakeProvider{replies: []string{
		sse(
			`{"type":"message_start","message":{"usage":{"input_tokens":12,"output_tokens":1}}}`,
			`{"type":"content_block_start","index":0,"content_block":{"type":"server_tool_use","id":"srvtoolu_1","name":"web_search","input":{}}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"query\":\"北京天气\"}"}}`,
			`{"type":"content_block_stop","index":0}`,
			`{"type":"content_block_start","index":1,"content_block":{"type":"web_search_tool_result","tool_use_id":"srvtoolu_1","content":[{"type":"web_search_result","title":"北京天气预报","url":"https://weather.example/bj","snippet":"晴，最高 3℃","encrypted_content":"enc1"}]}}`,
			`{"type":"content_block_stop","index":1}`,
			`{"type":"content_block_start","index":2,"content_block":{"type":"tool_use","id":"toolu_1","name":"echo","input":{}}}`,
			`{"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":"{\"text\":\"abc\"}"}}`,
			`{"type":"content_block_stop","index":2}`,
			`{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":7}}`),
		sse(
			`{"type":"message_start","message":{"usage":{"input_tokens":30,"output_tokens":1}}}`,
			`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"done!"}}`,
			`{"type":"content_block_stop","index":0}`,
			`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":3}}`),
	}}
	srv := httptest.NewServer(f)
	defer srv.Close()
	m, _ := NewModel(ModelConfig{API: APIAnthropic, Provider: "deepseek", Model: "deepseek-flash", BaseURL: srv.URL, APIKey: "key"})
	var calls []string
	rec := &recorder{}
	opts := rec.opts(m, echoTool(&calls))
	opts.WebSearch = true
	res := Run(context.Background(), opts)
	checkLoop(t, res, rec, calls)

	first := f.requests[0]
	if th, _ := first["thinking"].(map[string]any); th["type"] != "disabled" {
		t.Fatalf("thinking = %v", first["thinking"])
	}
	tools := first["tools"].([]any)
	if ws := tools[len(tools)-1].(map[string]any); ws["type"] != "web_search_20250305" || ws["name"] != "web_search" {
		t.Fatalf("tools = %v", tools)
	}

	if !strings.HasPrefix(rec.types(), "tool_start,tool_end,tool_start,tool_end") {
		t.Fatalf("events = %s", rec.types())
	}
	if e := rec.events[0]; e.Meta != (ToolMeta{Label: "联网搜索", Kind: "read", Summary: "北京天气"}) {
		t.Fatalf("search start event = %+v", e)
	}
	if e := rec.events[1]; e.ToolCallID != "srvtoolu_1" || e.Name != "web_search" || !strings.Contains(e.Output, "https://weather.example/bj") {
		t.Fatalf("search end event = %+v", e)
	}

	stored := rec.messages[1].Content
	if stored[0].Type != BlockServerToolCall || stored[0].Arguments["query"] != "北京天气" {
		t.Fatalf("stored call = %+v", stored[0])
	}
	if r := stored[1]; r.Type != BlockServerToolResult || r.Name != "web_search" || r.IsError || !strings.Contains(r.Text, "晴，最高 3℃") {
		t.Fatalf("stored result = %+v", r)
	}

	// 搜索结果原样回传，后续步骤才看得到。
	asst := f.requests[1]["messages"].([]any)[1].(map[string]any)["content"].([]any)
	call, result := asst[0].(map[string]any), asst[1].(map[string]any)
	if call["type"] != "server_tool_use" || call["id"] != "srvtoolu_1" || call["input"].(map[string]any)["query"] != "北京天气" {
		t.Fatalf("replayed call = %v", call)
	}
	item := result["content"].([]any)[0].(map[string]any)
	if result["type"] != "web_search_tool_result" || result["tool_use_id"] != "srvtoolu_1" || item["encrypted_content"] != "enc1" {
		t.Fatalf("replayed result = %v", result)
	}
}

func TestAnthropicDropsUnansweredServerCall(t *testing.T) {
	m := &anthropicModel{}
	msgs := m.convert([]Message{
		UserMessage("hi"),
		{Role: RoleAssistant, API: APIAnthropic, Content: Content{
			{Type: BlockServerToolCall, ID: "srvtoolu_1", Name: "web_search", Arguments: map[string]any{"query": "x"}},
			{Type: "text", Text: "被打断了"},
		}},
	})
	blocks := msgs[1]["content"].([]map[string]any)
	if len(blocks) != 1 || blocks[0]["type"] != "text" {
		t.Fatalf("blocks = %v", blocks)
	}
}

func TestSearchErrorResult(t *testing.T) {
	b := serverResult([]byte(`{"type":"web_search_tool_result","tool_use_id":"s","content":{"type":"web_search_tool_result_error","error_code":"max_uses_exceeded"}}`), "s", nil)
	if !b.IsError || !strings.Contains(b.Text, "max_uses_exceeded") {
		t.Fatalf("result = %+v", b)
	}
}

func TestWebSearchFields(t *testing.T) {
	for _, c := range []struct {
		cfg   ModelConfig
		reply string
		check func(req map[string]any) bool
	}{
		{
			ModelConfig{API: APIOpenAI, Provider: "openai", Model: "gpt-x"},
			sse(`{"choices":[{"delta":{"content":"ok"},"finish_reason":"stop"}]}`, `[DONE]`),
			func(req map[string]any) bool { _, ok := req["web_search_options"].(map[string]any); return ok },
		},
		{
			ModelConfig{API: APIGoogle, Provider: "google", Model: "gemini-x"},
			sse(`{"candidates":[{"content":{"parts":[{"text":"ok"}]},"finishReason":"STOP"}]}`),
			func(req map[string]any) bool {
				tools, _ := req["tools"].([]any)
				return len(tools) == 1 && tools[0].(map[string]any)["google_search"] != nil
			},
		},
	} {
		f := &fakeProvider{replies: []string{c.reply}}
		srv := httptest.NewServer(f)
		c.cfg.BaseURL, c.cfg.APIKey = srv.URL, "key"
		m, _ := NewModel(c.cfg)
		Run(context.Background(), RunOptions{Model: m, Prompt: "hi", WebSearch: true})
		srv.Close()
		if !c.check(f.requests[0]) {
			t.Fatalf("%s request = %v", c.cfg.Provider, f.requests[0])
		}
	}
}
