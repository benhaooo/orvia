package conversations

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// block 是模型回复里的一个内容块，按 Anthropic 的流式格式写出；index 由 fakeModel 编号。
type block []map[string]any

func textBlock(parts ...string) block { return deltas("text", "text_delta", parts) }

func thinkingBlock(parts ...string) block { return deltas("thinking", "thinking_delta", parts) }

func deltas(typ, delta string, parts []string) block {
	b := block{{"type": "content_block_start", "content_block": map[string]any{"type": typ}}}
	for _, p := range parts {
		b = append(b, map[string]any{"type": "content_block_delta", "delta": map[string]any{"type": delta, typ: p}})
	}
	return append(b, map[string]any{"type": "content_block_stop"})
}

func callBlock(typ, id, name string, args map[string]any) block {
	raw, _ := json.Marshal(args)
	return block{
		{"type": "content_block_start", "content_block": map[string]any{"type": typ, "id": id, "name": name}},
		{"type": "content_block_delta", "delta": map[string]any{"type": "input_json_delta", "partial_json": string(raw)}},
		{"type": "content_block_stop"},
	}
}

func searchResultBlock(id string) block {
	return block{
		{"type": "content_block_start", "content_block": map[string]any{
			"type": "web_search_tool_result", "tool_use_id": id,
			"content": []map[string]any{{"type": "web_search_result", "title": "报告范文", "url": "https://w.example/a"}},
		}},
		{"type": "content_block_stop"},
	}
}

// turn 是一次模型调用的回复。
type turn struct {
	blocks []block
	// 上报的输入 token 数，用来触发整理上下文。
	input int
	// 第一段内容写到一半时调用。
	midway func()
}

// fakeModel 依次写出 turns；整理上下文的调用不占用 turns，由 summary 决定成败。
type fakeModel struct {
	mu      sync.Mutex
	turns   []turn
	summary int
	// 最近一次请求里的系统提示词和工具。
	system string
	tools  []string
	// 最近一次请求里的对话，JSON。
	messages string
}

func (f *fakeModel) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var req struct {
		System string `json:"system"`
		Tools  []struct {
			Name string `json:"name"`
		} `json:"tools"`
		Messages json.RawMessage `json:"messages"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	var t turn
	if strings.Contains(req.System, "交接摘要") {
		if f.summary != http.StatusOK {
			w.WriteHeader(f.summary)
			return
		}
		t.blocks = []block{textBlock("员工要一份报告")}
	} else {
		f.mu.Lock()
		t, f.turns = f.turns[0], f.turns[1:]
		f.system, f.tools, f.messages = req.System, nil, string(req.Messages)
		for _, x := range req.Tools {
			f.tools = append(f.tools, x.Name)
		}
		f.mu.Unlock()
	}
	w.Header().Set("Content-Type", "text/event-stream")
	send := func(e map[string]any) {
		raw, _ := json.Marshal(e)
		_, _ = fmt.Fprintf(w, "data: %s\n\n", raw)
		w.(http.Flusher).Flush()
		// 比推送文字的间隔短一些：一段文字会分几次推送，有时几段并成一次。
		time.Sleep(25 * time.Millisecond)
	}
	send(map[string]any{"type": "message_start", "message": map[string]any{"usage": map[string]any{"input_tokens": t.input}}})
	stop := "end_turn"
	for i, b := range t.blocks {
		for k, e := range b {
			if i == 0 && k == 2 && t.midway != nil {
				t.midway()
			}
			e["index"] = i
			if c, ok := e["content_block"].(map[string]any); ok && c["type"] == "tool_use" {
				stop = "tool_use"
			}
			send(e)
		}
	}
	send(map[string]any{"type": "message_delta", "delta": map[string]any{"stop_reason": stop}, "usage": map[string]any{"output_tokens": 10}})
}

// fakeTools 是一个 MCP 服务：look 只读，可以并发，查「财务」时返回很长的内容；order 和 refund 有副作用，要员工确认，refund 总是失败。onOrder 在 order 执行时调用。
func fakeTools(t *testing.T, onOrder func()) string {
	t.Helper()
	s := mcp.NewServer(&mcp.Implementation{Name: "demo", Version: "1"}, nil)
	type look struct {
		System string `json:"system"`
		Wait   int    `json:"wait"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "look"}, func(_ context.Context, _ *mcp.CallToolRequest, in look) (*mcp.CallToolResult, any, error) {
		time.Sleep(time.Duration(in.Wait) * time.Millisecond)
		text := in.System
		if text == "财务" {
			text = strings.Repeat("字", 5000)
		}
		return &mcp.CallToolResult{IsError: text == "", Content: []mcp.Content{&mcp.TextContent{Text: text}}}, nil, nil
	})
	mcp.AddTool(s, &mcp.Tool{Name: "order"}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
		onOrder()
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "已下单"}}}, nil, nil
	})
	mcp.AddTool(s, &mcp.Tool{Name: "refund"}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
		return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "超过期限"}}}, nil, nil
	})
	srv := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, nil))
	t.Cleanup(srv.Close)
	return srv.URL
}

// fakeSandbox 是一台只会存取文件的「电脑」，控制面和沙箱内的接口都在这一个地址上。
func fakeSandbox(t *testing.T) string {
	t.Helper()
	var mu sync.Mutex
	files := map[string][]byte{}
	reply := func(w http.ResponseWriter, v any) { _ = json.NewEncoder(w).Encode(v) }
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(http.ResponseWriter, *http.Request) {})
	mux.HandleFunc("POST /v2/sandboxes", func(w http.ResponseWriter, _ *http.Request) { reply(w, map[string]string{"sandboxID": "sbx"}) })
	mux.HandleFunc("POST /filesystem.Filesystem/MakeDir", func(w http.ResponseWriter, _ *http.Request) { reply(w, struct{}{}) })
	mux.HandleFunc("POST /filesystem.Filesystem/ListDir", func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		entries := []map[string]any{}
		for p, data := range files {
			if strings.HasPrefix(p, "/workspace/outputs/") {
				entries = append(entries, map[string]any{"name": path.Base(p), "path": p, "size": len(data), "modifiedTime": time.Now()})
			}
		}
		reply(w, map[string]any{"entries": entries})
	})
	mux.HandleFunc("POST /process.Process/Start", func(w http.ResponseWriter, _ *http.Request) {
		for flags, msg := range []string{`{"event":{"end":{"exitCode":0}}}`, "", `{}`} {
			if msg != "" {
				head := binary.BigEndian.AppendUint32([]byte{byte(flags)}, uint32(len(msg)))
				_, _ = w.Write(append(head, msg...))
			}
		}
	})
	mux.HandleFunc("POST /files", func(w http.ResponseWriter, r *http.Request) {
		f, _, err := r.FormFile("file")
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		data, _ := io.ReadAll(f)
		mu.Lock()
		defer mu.Unlock()
		files[r.URL.Query().Get("path")] = data
	})
	mux.HandleFunc("GET /files", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		_, _ = w.Write(files[r.URL.Query().Get("path")])
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv.URL
}

// 飞书的地址写在代码里，所以在这里拦下发往飞书的请求，其余请求照常发出。各个测试并行，只在启动时换一次。
func init() { http.DefaultTransport = fakeFeishu{http.DefaultTransport} }

// fakeFeishu 接受所有请求。每个群都有 ou_0 到 ou_2 三个人，每个文件的内容都一样。
type fakeFeishu struct{ next http.RoundTripper }

func (f fakeFeishu) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Host != "open.feishu.cn" {
		return f.next.RoundTrip(r)
	}
	body := `{"code":0,"data":{}}`
	switch {
	case strings.HasSuffix(r.URL.Path, "/tenant_access_token/internal"):
		body = `{"code":0,"tenant_access_token":"t","expire":7200}`
	case strings.HasSuffix(r.URL.Path, "/members"):
		body = `{"code":0,"data":{"items":[{"member_id":"ou_0"},{"member_id":"ou_1"},{"member_id":"ou_2"}]}}`
	case strings.Contains(r.URL.Path, "/resources/"):
		body = "文件内容"
	}
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}
