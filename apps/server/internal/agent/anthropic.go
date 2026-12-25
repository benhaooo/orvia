package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

type anthropicModel struct{ modelInfo }

const anthropicDefaultMaxTokens = 8192

func (m *anthropicModel) Stream(ctx context.Context, req Request, onDelta func(Delta)) Message {
	msg := m.newMessage()
	maxTokens := m.maxTokens
	if maxTokens <= 0 {
		maxTokens = anthropicDefaultMaxTokens
	}
	body := map[string]any{
		"model":      m.model,
		"max_tokens": maxTokens,
		"messages":   cacheTail(m.convert(req.Messages)),
		"stream":     true,
	}
	// 不传时 DeepSeek 等兼容服务默认开启思考，显式关闭以保持各服务行为一致。
	body["thinking"] = map[string]any{"type": "disabled"}
	if req.System != "" {
		body["system"] = req.System
	}
	tools := make([]map[string]any, 0, len(req.Tools)+1)
	for _, t := range req.Tools {
		tools = append(tools, map[string]any{"name": t.Name, "description": t.Description, "input_schema": t.Parameters})
	}
	if req.WebSearch {
		tools = append(tools, map[string]any{"type": "web_search_20250305", "name": "web_search"})
	}
	if len(tools) > 0 {
		body["tools"] = tools
	}

	url := m.baseURL + "/v1/messages"
	if strings.HasSuffix(m.baseURL, "/v1") {
		url = m.baseURL + "/messages"
	}
	res, err := post(ctx, url, map[string]string{"x-api-key": m.apiKey, "anthropic-version": "2023-06-01"}, body)
	if err != nil {
		fail(ctx, &msg, err)
		return msg
	}
	defer res.Body.Close()

	// 按流式事件里的 index 追踪内容块；工具参数会以 JSON 片段流式到达。
	type acc struct {
		block int
		args  strings.Builder
	}
	open := map[int]*acc{}
	// 服务端工具开始执行的时间，按调用 ID。
	searching := map[string]time.Time{}
	stop := ""
	err = readSSE(res.Body, func(_ string, data []byte) error {
		var ev struct {
			Type    string `json:"type"`
			Index   int    `json:"index"`
			Message struct {
				Usage anthropicUsage `json:"usage"`
			} `json:"message"`
			ContentBlock struct {
				Type      string `json:"type"`
				ID        string `json:"id"`
				Name      string `json:"name"`
				Data      string `json:"data"`
				ToolUseID string `json:"tool_use_id"`
			} `json:"content_block"`
			Delta struct {
				Type        string `json:"type"`
				Text        string `json:"text"`
				Thinking    string `json:"thinking"`
				Signature   string `json:"signature"`
				PartialJSON string `json:"partial_json"`
				StopReason  string `json:"stop_reason"`
			} `json:"delta"`
			Usage *anthropicUsage `json:"usage"`
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(data, &ev) != nil {
			return nil //nolint:nilerr // 跳过解析不了的事件，不中断整个流。
		}
		var raw struct {
			ContentBlock json.RawMessage `json:"content_block"`
		}
		switch ev.Type {
		case "message_start":
			ev.Message.Usage.apply(msg.Usage)
		case "content_block_start":
			b := Block{Type: "text"}
			switch ev.ContentBlock.Type {
			case "thinking":
				b = Block{Type: "thinking"}
			case "redacted_thinking":
				b = Block{Type: "thinking", Thinking: "[Reasoning redacted]", ThinkingSignature: ev.ContentBlock.Data, Redacted: true}
			case "tool_use":
				b = Block{Type: "toolCall", ID: ev.ContentBlock.ID, Name: ev.ContentBlock.Name}
			case "server_tool_use":
				b = Block{Type: BlockServerToolCall, ID: ev.ContentBlock.ID, Name: ev.ContentBlock.Name}
			default:
				// 服务端工具的结果块（如 web_search_tool_result）一次性完整到达，没有增量。
				if strings.HasSuffix(ev.ContentBlock.Type, "_tool_result") {
					_ = json.Unmarshal(data, &raw)
					b = serverResult(raw.ContentBlock, ev.ContentBlock.ToolUseID, msg.Content)
					if t, ok := searching[b.ID]; ok {
						b.DurationMs = time.Since(t).Milliseconds()
					}
					msg.Content = append(msg.Content, b)
					onDelta(Delta{Server: &b})
					return nil
				}
			}
			msg.Content = append(msg.Content, b)
			open[ev.Index] = &acc{block: len(msg.Content) - 1}
		case "content_block_delta":
			a := open[ev.Index]
			if a == nil {
				return nil
			}
			b := &msg.Content[a.block]
			switch ev.Delta.Type {
			case "text_delta":
				b.Text += ev.Delta.Text
				onDelta(Delta{Text: ev.Delta.Text})
			case "thinking_delta":
				b.Thinking += ev.Delta.Thinking
				onDelta(Delta{Thinking: true, Text: ev.Delta.Thinking})
			case "signature_delta":
				b.ThinkingSignature += ev.Delta.Signature
			case "input_json_delta":
				a.args.WriteString(ev.Delta.PartialJSON)
			}
		case "content_block_stop":
			if a := open[ev.Index]; a != nil {
				switch b := &msg.Content[a.block]; b.Type {
				case "toolCall":
					b.Arguments = parseArgs(a.args.String())
				case BlockServerToolCall:
					b.Arguments = parseArgs(a.args.String())
					searching[b.ID] = time.Now()
					call := *b
					onDelta(Delta{Server: &call})
				}
			}
		case "message_delta":
			if ev.Delta.StopReason != "" {
				stop = ev.Delta.StopReason
			}
			if ev.Usage != nil {
				ev.Usage.apply(msg.Usage)
			}
		case "error":
			return errors.New(ev.Error.Message)
		}
		return nil
	})
	for i := range msg.Content {
		if t := msg.Content[i].Type; (t == "toolCall" || t == BlockServerToolCall) && msg.Content[i].Arguments == nil {
			msg.Content[i].Arguments = map[string]any{}
		}
	}
	if err != nil {
		fail(ctx, &msg, err)
		m.finish(&msg)
		return msg
	}
	switch stop {
	case "tool_use":
		msg.StopReason = StopToolUse
	case "max_tokens":
		msg.StopReason = StopLength
	case "refusal":
		msg.StopReason = StopError
		msg.ErrorMessage = "the model refused to answer"
	default:
		msg.StopReason = StopDone
	}
	msg.Usage.TotalTokens = 0
	m.finish(&msg)
	return msg
}

type anthropicUsage struct {
	InputTokens              *int `json:"input_tokens"`
	OutputTokens             *int `json:"output_tokens"`
	CacheReadInputTokens     *int `json:"cache_read_input_tokens"`
	CacheCreationInputTokens *int `json:"cache_creation_input_tokens"`
}

func (a anthropicUsage) apply(u *Usage) {
	if a.InputTokens != nil {
		u.Input = *a.InputTokens
	}
	if a.OutputTokens != nil {
		u.Output = *a.OutputTokens
	}
	if a.CacheReadInputTokens != nil {
		u.CacheRead = *a.CacheReadInputTokens
	}
	if a.CacheCreationInputTokens != nil {
		u.CacheWrite = *a.CacheCreationInputTokens
	}
}

// Anthropic 不自动缓存，只缓存打了 cache_control 标记的位置之前的内容（渲染顺序是 tools、system、messages）。
// 标记打在最后一块上；下一次请求从它的位置往回找上一次写入的缓存，最多往回找 20 个位置。一步只新增几块，所以总能找到。
// 思考块不能打标记，从末尾往前找第一个能打的块。
func cacheTail(msgs []map[string]any) []map[string]any {
	if len(msgs) == 0 {
		return msgs
	}
	blocks := msgs[len(msgs)-1]["content"].([]map[string]any)
	for _, block := range slices.Backward(blocks) {
		if t := block["type"]; t != "thinking" && t != "redacted_thinking" {
			block["cache_control"] = map[string]any{"type": "ephemeral"}
			break
		}
	}
	return msgs
}

var badToolID = regexp.MustCompile(`[^a-zA-Z0-9_-]`)

// 把其他提供商生成的 tool ID 清洗成符合 Anthropic 规范的格式（仅字母数字及 _-，最长 64 字符）。
func toolID(id string) string {
	id = badToolID.ReplaceAllString(id, "_")
	if len(id) > 64 {
		id = id[:64]
	}
	return id
}

// 将对话转换为 Anthropic Messages API 轮次格式：tool_result 放入 user 轮次，且连续同角色轮次会合并（API 要求角色严格交替）。
func (m *anthropicModel) convert(msgs []Message) []map[string]any {
	var out []map[string]any
	add := func(role string, blocks []map[string]any) {
		if len(blocks) == 0 {
			return
		}
		if n := len(out); n > 0 && out[n-1]["role"] == role {
			out[n-1]["content"] = append(out[n-1]["content"].([]map[string]any), blocks...)
			return
		}
		out = append(out, map[string]any{"role": role, "content": blocks})
	}
	for _, msg := range msgs {
		switch msg.Role {
		case RoleUser:
			if t := msg.Text(); t != "" {
				add("user", []map[string]any{{"type": "text", "text": t}})
			}
		case RoleAssistant:
			var blocks []map[string]any
			sameAPI := msg.API == APIAnthropic
			// 服务端工具的调用和结果必须成对回传；中途被打断只有调用的，两块都不发。
			answered := map[string]bool{}
			for _, b := range msg.Content {
				if b.Type == BlockServerToolResult && len(b.Raw) > 0 {
					answered[b.ID] = true
				}
			}
			for _, b := range msg.Content {
				switch b.Type {
				case "text":
					if strings.TrimSpace(b.Text) != "" {
						blocks = append(blocks, map[string]any{"type": "text", "text": b.Text})
					}
				case "thinking":
					// 思考块必须附带签名，且只能回传给签发它的同一 API。
					if !sameAPI || b.ThinkingSignature == "" {
						continue
					}
					if b.Redacted {
						blocks = append(blocks, map[string]any{"type": "redacted_thinking", "data": b.ThinkingSignature})
					} else {
						blocks = append(blocks, map[string]any{"type": "thinking", "thinking": b.Thinking, "signature": b.ThinkingSignature})
					}
				case "toolCall":
					args := b.Arguments
					if args == nil {
						args = map[string]any{}
					}
					blocks = append(blocks, map[string]any{"type": "tool_use", "id": toolID(b.ID), "name": b.Name, "input": args})
				case BlockServerToolCall:
					if sameAPI && answered[b.ID] {
						blocks = append(blocks, map[string]any{"type": "server_tool_use", "id": b.ID, "name": b.Name, "input": b.Arguments})
					}
				case BlockServerToolResult:
					if sameAPI && answered[b.ID] {
						var raw map[string]any
						if json.Unmarshal(b.Raw, &raw) == nil {
							blocks = append(blocks, raw)
						}
					}
				}
			}
			add("assistant", blocks)
		case RoleToolResult:
			text := msg.ResultText()
			if text == "" {
				text = "(no output)"
			}
			content := []map[string]any{{"type": "text", "text": text}}
			for _, im := range msg.Images() {
				content = append(content, map[string]any{"type": "image", "source": map[string]any{"type": "base64", "media_type": im.MimeType, "data": im.Data}})
			}
			add("user", []map[string]any{{
				"type": "tool_result", "tool_use_id": toolID(msg.ToolCallID), "content": content, "is_error": msg.IsError,
			}})
		}
	}
	return out
}

// serverResult 把服务端工具的结果块整理成 serverToolResult：原始块留作回传，标题、网址和摘要拼成可读文本。
func serverResult(raw json.RawMessage, id string, content Content) Block {
	b := Block{Type: BlockServerToolResult, ID: id, Raw: raw}
	for _, c := range content {
		if c.Type == BlockServerToolCall && c.ID == id {
			b.Name = c.Name
		}
	}
	var r struct {
		Content json.RawMessage `json:"content"`
	}
	_ = json.Unmarshal(raw, &r)
	var items []struct {
		Title   string `json:"title"`
		URL     string `json:"url"`
		Snippet string `json:"snippet"`
	}
	if json.Unmarshal(r.Content, &items) != nil {
		// 出错时 content 是 {type: "..._tool_result_error", error_code} 对象。
		var e struct {
			ErrorCode string `json:"error_code"`
		}
		_ = json.Unmarshal(r.Content, &e)
		b.IsError, b.Text = true, "搜索失败："+e.ErrorCode
		return b
	}
	var t strings.Builder
	for i, it := range items {
		fmt.Fprintf(&t, "%d. %s %s\n", i+1, it.Title, it.URL)
		if s := strings.TrimSpace(it.Snippet); s != "" {
			t.WriteString("   " + s + "\n")
		}
	}
	b.Text = strings.TrimSpace(t.String())
	if b.Text == "" {
		b.Text = "没有搜到结果"
	}
	return b
}
