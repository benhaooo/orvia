package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeProvider struct {
	mu       sync.Mutex
	replies  []string
	requests []map[string]any
	paths    []string
}

func (f *fakeProvider) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	var req map[string]any
	_ = json.Unmarshal(body, &req)
	f.mu.Lock()
	f.requests = append(f.requests, req)
	f.paths = append(f.paths, r.URL.String())
	reply := f.replies[0]
	f.replies = f.replies[1:]
	f.mu.Unlock()
	w.Header().Set("content-type", "text/event-stream")
	_, _ = io.WriteString(w, reply)
}

func sse(events ...string) string {
	var b strings.Builder
	for _, e := range events {
		b.WriteString("data: " + e + "\n\n")
	}
	return b.String()
}

func echoTool(calls *[]string) *Tool {
	return &Tool{
		Name: "echo", Label: "回声", Description: "echo text",
		Parameters: map[string]any{"type": "object", "properties": map[string]any{"text": map[string]any{"type": "string"}}},
		Execute: func(_ context.Context, args json.RawMessage) (Result, error) {
			var p struct{ Text string }
			_ = json.Unmarshal(args, &p)
			*calls = append(*calls, p.Text)
			return Result{Text: "echo:" + p.Text, Details: map[string]any{"n": 1}}, nil
		},
	}
}

type recorder struct {
	events   []Event
	messages []Message
}

func (r *recorder) opts(m Model, tools ...*Tool) RunOptions {
	return RunOptions{
		Model: m, System: "sys", Prompt: "hi", Tools: tools,
		OnEvent:   func(e Event) { r.events = append(r.events, e) },
		OnMessage: func(msg Message) error { r.messages = append(r.messages, msg); return nil },
	}
}

func (r *recorder) types() string {
	var t []string
	for _, e := range r.events {
		t = append(t, e.Type)
	}
	return strings.Join(t, ",")
}

func checkLoop(t *testing.T, res RunResult, rec *recorder, calls []string) {
	t.Helper()
	if res.Error != "" || res.Aborted {
		t.Fatalf("run failed: %+v", res)
	}
	if res.Text != "done!" {
		t.Fatalf("text = %q", res.Text)
	}
	if len(calls) != 1 || calls[0] != "abc" {
		t.Fatalf("tool calls = %v", calls)
	}
	roles := []string{}
	for _, m := range rec.messages {
		roles = append(roles, m.Role)
	}
	if strings.Join(roles, ",") != "user,assistant,toolResult,assistant" {
		t.Fatalf("messages = %v", roles)
	}
	if got := rec.messages[2].ResultText(); got != "echo:abc" {
		t.Fatalf("tool result = %q", got)
	}
	if !strings.Contains(rec.types(), "tool_start,tool_end") || !strings.HasSuffix(rec.types(), "text") {
		t.Fatalf("events = %s", rec.types())
	}
	// 开始、结束的事件，存下的调用，和审计用的调用，名称都一样。
	for _, e := range rec.events {
		if e.Name == "echo" && e.Meta.Label != "回声" {
			t.Fatalf("%s has no label: %+v", e.Type, e)
		}
	}
	if call := rec.messages[2].Call; call.Name != "echo" || call.Meta.Label != "回声" || call.Arguments["text"] != "abc" || rec.messages[1].ToolCalls()[0].Meta != call.Meta {
		t.Fatalf("call = %+v", call)
	}
	if res.Usage.TotalTokens == 0 {
		t.Fatalf("no usage: %+v", res.Usage)
	}
	// 持久化后的消息（messages.data）反序列化回来必须保持一致。
	for _, m := range rec.messages {
		raw, _ := json.Marshal(m)
		var back Message
		if err := json.Unmarshal(raw, &back); err != nil || back.Role != m.Role || len(back.Content) != len(m.Content) {
			t.Fatalf("round trip of %s: %v", raw, err)
		}
	}
}

func TestOpenAILoop(t *testing.T) {
	f := &fakeProvider{replies: []string{
		sse(
			`{"choices":[{"delta":{"reasoning_content":"thinking..."}}]}`,
			`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_1","function":{"name":"echo","arguments":"{\"te"}}]}}]}`,
			`{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"xt\":\"abc\"}"}}]},"finish_reason":"tool_calls"}]}`,
			`{"choices":[],"usage":{"prompt_tokens":10,"completion_tokens":5,"prompt_cache_hit_tokens":4}}`,
			`[DONE]`),
		sse(`{"choices":[{"delta":{"content":"done"}}]}`, `{"choices":[{"delta":{"content":"!"},"finish_reason":"stop"}]}`,
			`{"choices":[],"usage":{"prompt_tokens":20,"completion_tokens":2}}`, `[DONE]`),
	}}
	srv := httptest.NewServer(f)
	defer srv.Close()
	m, err := NewModel(ModelConfig{API: APIOpenAI, Provider: "deepseek", Model: "deepseek-flash", BaseURL: srv.URL, APIKey: "key", Price: Price{Input: 0.14, Output: 0.28, CacheRead: 0.0028}})
	if err != nil {
		t.Fatal(err)
	}
	var calls []string
	rec := &recorder{}
	res := Run(context.Background(), rec.opts(m, echoTool(&calls)))
	checkLoop(t, res, rec, calls)

	if f.paths[0] != "/chat/completions" {
		t.Fatalf("path = %s", f.paths[0])
	}
	first := f.requests[0]
	if th, _ := first["thinking"].(map[string]any); th["type"] != "disabled" {
		t.Fatalf("deepseek thinking not disabled: %v", first["thinking"])
	}
	msgs := f.requests[1]["messages"].([]any)
	if len(msgs) != 4 {
		t.Fatalf("second request messages = %d", len(msgs))
	}
	asst := msgs[2].(map[string]any)
	if asst["reasoning_content"] != "thinking..." || asst["tool_calls"] == nil {
		t.Fatalf("assistant turn = %v", asst)
	}
	tool := msgs[3].(map[string]any)
	if tool["role"] != "tool" || tool["tool_call_id"] != "call_1" || tool["content"] != "echo:abc" {
		t.Fatalf("tool turn = %v", tool)
	}
	if u := rec.messages[1].Usage; u.Input != 6 || u.CacheRead != 4 || u.Output != 5 || u.Cost.Total == 0 {
		t.Fatalf("usage = %+v", u)
	}
}

func TestAnthropicLoop(t *testing.T) {
	f := &fakeProvider{replies: []string{
		sse(
			`{"type":"message_start","message":{"usage":{"input_tokens":12,"output_tokens":1}}}`,
			`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":""}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"hmm"}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"sig1"}}`,
			`{"type":"content_block_stop","index":0}`,
			`{"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"toolu_1","name":"echo","input":{}}}`,
			`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"{\"text\":"}}`,
			`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"\"abc\"}"}}`,
			`{"type":"content_block_stop","index":1}`,
			`{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":7}}`,
			`{"type":"message_stop"}`),
		sse(
			`{"type":"message_start","message":{"usage":{"input_tokens":30,"output_tokens":1}}}`,
			`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"done!"}}`,
			`{"type":"content_block_stop","index":0}`,
			`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":3}}`),
	}}
	srv := httptest.NewServer(f)
	defer srv.Close()
	m, _ := NewModel(ModelConfig{API: APIAnthropic, Provider: "anthropic", Model: "claude-x", BaseURL: srv.URL, APIKey: "key"})
	var calls []string
	rec := &recorder{}
	res := Run(context.Background(), rec.opts(m, echoTool(&calls)))
	checkLoop(t, res, rec, calls)

	if f.paths[0] != "/v1/messages" || f.requests[0]["system"] != "sys" || f.requests[0]["max_tokens"] == nil {
		t.Fatalf("request = %s %v", f.paths[0], f.requests[0])
	}
	msgs := f.requests[1]["messages"].([]any)
	if len(msgs) != 3 {
		t.Fatalf("messages = %v", msgs)
	}
	asst := msgs[1].(map[string]any)["content"].([]any)
	if asst[0].(map[string]any)["signature"] != "sig1" || asst[1].(map[string]any)["type"] != "tool_use" {
		t.Fatalf("assistant blocks = %v", asst)
	}
	result := msgs[2].(map[string]any)["content"].([]any)[0].(map[string]any)
	if result["type"] != "tool_result" || result["tool_use_id"] != "toolu_1" {
		t.Fatalf("tool result = %v", result)
	}

	// 回归：Anthropic 只缓存打了标记的位置，以前一个标记都没有，Claude 每一步都全价重发。
	for i, req := range f.requests {
		marks := 0
		msgs := req["messages"].([]any)
		for j, msg := range msgs {
			blocks := msg.(map[string]any)["content"].([]any)
			for k, b := range blocks {
				if b.(map[string]any)["cache_control"] == nil {
					continue
				}
				marks++
				if j != len(msgs)-1 || k != len(blocks)-1 {
					t.Fatalf("request %d: mark on message %d block %d, want only the last block", i, j, k)
				}
			}
		}
		if marks != 1 {
			t.Fatalf("request %d: %d marks on messages, want 1", i, marks)
		}
	}
}

func TestGoogleLoop(t *testing.T) {
	f := &fakeProvider{replies: []string{
		sse(`{"candidates":[{"content":{"parts":[{"functionCall":{"name":"echo","args":{"text":"abc"}},"thoughtSignature":"ts1"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":9,"candidatesTokenCount":4,"totalTokenCount":13}}`),
		sse(`{"candidates":[{"content":{"parts":[{"text":"done"}]}}]}`,
			`{"candidates":[{"content":{"parts":[{"text":"!"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":20,"candidatesTokenCount":2,"totalTokenCount":22}}`),
	}}
	srv := httptest.NewServer(f)
	defer srv.Close()
	m, _ := NewModel(ModelConfig{API: APIGoogle, Provider: "google", Model: "gemini-x", BaseURL: srv.URL, APIKey: "key"})
	var calls []string
	rec := &recorder{}
	res := Run(context.Background(), rec.opts(m, echoTool(&calls)))
	checkLoop(t, res, rec, calls)

	if !strings.HasPrefix(f.paths[0], "/models/gemini-x:streamGenerateContent") {
		t.Fatalf("path = %s", f.paths[0])
	}
	contents := f.requests[1]["contents"].([]any)
	model := contents[1].(map[string]any)["parts"].([]any)[0].(map[string]any)
	if model["thoughtSignature"] != "ts1" {
		t.Fatalf("signature not sent back: %v", model)
	}
	resp := contents[2].(map[string]any)["parts"].([]any)[0].(map[string]any)["functionResponse"].(map[string]any)
	if resp["name"] != "echo" {
		t.Fatalf("function response = %v", resp)
	}
}

func TestProviderError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":{"message":"bad key"}}`)
	}))
	defer srv.Close()
	m, _ := NewModel(ModelConfig{API: APIOpenAI, Provider: "openai", Model: "x", BaseURL: srv.URL, APIKey: "key"})
	rec := &recorder{}
	res := Run(context.Background(), rec.opts(m))
	if !strings.Contains(res.Error, "bad key") || len(rec.messages) != 2 || rec.messages[1].StopReason != StopError {
		t.Fatalf("res = %+v", res)
	}
}

func TestAbort(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "text/event-stream")
		_, _ = io.WriteString(w, "data: "+`{"choices":[{"delta":{"content":"partial"}}]}`+"\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer srv.Close()
	m, _ := NewModel(ModelConfig{API: APIOpenAI, Provider: "openai", Model: "x", BaseURL: srv.URL, APIKey: "key"})
	ctx, cancel := context.WithCancel(context.Background())
	rec := &recorder{}
	opts := rec.opts(m)
	opts.OnEvent = func(e Event) {
		if e.Type == "text" {
			cancel()
		}
	}
	done := make(chan RunResult)
	go func() { done <- Run(ctx, opts) }()
	select {
	case res := <-done:
		if !res.Aborted || res.Text != "partial" {
			t.Fatalf("res = %+v", res)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("abort did not stop the run")
	}
}

func TestPrepareHistory(t *testing.T) {
	call := func(id string) Message {
		return Message{Role: RoleAssistant, Content: Content{{Type: "toolCall", ID: id, Name: "echo"}}, StopReason: StopToolUse}
	}
	result := func(id string) Message { return Message{Role: RoleToolResult, ToolCallID: id} }
	msgs := []Message{
		{Role: RoleAssistant, Content: Content{{Type: "text", Text: "orphan"}}},
		UserMessage("a"), call("1"), result("1"),
		{Role: RoleAssistant, Content: Content{{Type: "text", Text: "ok"}}, StopReason: StopDone},
		UserMessage("b"), call("2"), // 工具执行中途崩溃：缺少 toolResult
		UserMessage("c"),
		{Role: RoleAssistant, StopReason: StopError},
		UserMessage("d"),
	}
	got := PrepareHistory(msgs)
	var roles []string
	for _, m := range got {
		roles = append(roles, fmt.Sprintf("%s%s", m.Role, m.ToolCallID))
	}
	want := "user,assistant,toolResult1,assistant,user,user,user"
	if strings.Join(roles, ",") != want {
		t.Fatalf("got %v want %s", roles, want)
	}
}

func TestReadsStoredMessages(t *testing.T) {
	raw := []string{
		`{"role":"user","content":[{"type":"text","text":"你好"}],"timestamp":1}`,
		`{"role":"assistant","content":[{"type":"thinking","thinking":"t"},{"type":"text","text":"hi"},{"type":"toolCall","id":"c1","name":"read_doc","arguments":{"url":"x"}}],"api":"openai","provider":"deepseek","model":"deepseek-v4-flash","usage":{"input":1,"output":2,"cacheRead":0,"cacheWrite":0,"totalTokens":3,"cost":{"input":0,"output":0,"cacheRead":0,"cacheWrite":0,"total":0}},"stopReason":"toolUse","timestamp":2}`,
		`{"role":"toolResult","toolCallId":"c1","toolName":"read_doc","content":[{"type":"text","text":"doc"}],"details":{"chars":3},"isError":false,"timestamp":3}`,
	}
	var msgs []Message
	for _, r := range raw {
		var m Message
		if err := json.Unmarshal([]byte(r), &m); err != nil {
			t.Fatal(err)
		}
		msgs = append(msgs, m)
	}
	if msgs[0].Text() != "你好" || msgs[1].ToolCalls()[0].Arguments["url"] != "x" || msgs[2].ResultText() != "doc" {
		t.Fatalf("parsed = %+v", msgs)
	}
	conv := (&openaiModel{deepseek: true}).convert(Request{Messages: msgs})
	if len(conv) != 3 || conv[1]["reasoning_content"] != "t" {
		t.Fatalf("converted = %v", conv)
	}
}

func TestNewModelNeedsProtocolAndAddress(t *testing.T) {
	ok := ModelConfig{API: APIOpenAI, Provider: "custom", Model: "m", BaseURL: "https://api.example.com/v1"}
	if _, err := NewModel(ok); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*ModelConfig){
		"no protocol":      func(c *ModelConfig) { c.API = "" },
		"unknown protocol": func(c *ModelConfig) { c.API = "gemini" },
		"no address":       func(c *ModelConfig) { c.BaseURL = "" },
		"no model":         func(c *ModelConfig) { c.Model = "" },
	} {
		cfg := ok
		change(&cfg)
		if _, err := NewModel(cfg); err == nil {
			t.Errorf("%s: accepted %+v", name, cfg)
		}
	}
}
