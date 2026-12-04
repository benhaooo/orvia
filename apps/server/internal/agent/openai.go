package agent

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
)

// openaiModel speaks the Chat Completions API, which most vendors (DeepSeek, Qwen, Doubao, vLLM, ...) also offer.
type openaiModel struct {
	modelInfo
	// DeepSeek: thinking is switched off explicitly, and assistant turns carry reasoning_content.
	deepseek bool
}

func (m *openaiModel) Stream(ctx context.Context, req Request, onDelta func(Delta)) Message {
	msg := m.newMessage()
	body := map[string]any{
		"model":          m.model,
		"messages":       m.convert(req),
		"stream":         true,
		"stream_options": map[string]any{"include_usage": true},
	}
	if len(req.Tools) > 0 {
		tools := make([]map[string]any, len(req.Tools))
		for i, t := range req.Tools {
			tools[i] = map[string]any{"type": "function", "function": map[string]any{"name": t.Name, "description": t.Description, "parameters": t.Parameters}}
		}
		body["tools"] = tools
	} else if hasToolHistory(req.Messages) {
		// Some gateways require the tools parameter when the conversation has tool calls.
		body["tools"] = []any{}
	}
	if m.deepseek {
		body["thinking"] = map[string]any{"type": "disabled"}
	}
	if m.maxTokens > 0 {
		if m.deepseek {
			body["max_tokens"] = m.maxTokens
		} else {
			body["max_completion_tokens"] = m.maxTokens
		}
	}

	res, err := post(ctx, m.baseURL+"/chat/completions", map[string]string{"authorization": "Bearer " + m.apiKey}, body)
	if err != nil {
		fail(ctx, &msg, err)
		return msg
	}
	defer res.Body.Close()

	type callAcc struct {
		id, name string
		args     strings.Builder
	}
	calls := map[int]*callAcc{}
	finish := ""
	err = readSSE(res.Body, func(_ string, data []byte) error {
		var chunk struct {
			Error   json.RawMessage `json:"error"`
			Choices []struct {
				Delta struct {
					Content          *string `json:"content"`
					ReasoningContent *string `json:"reasoning_content"`
					Reasoning        *string `json:"reasoning"`
					ToolCalls        []struct {
						Index    int    `json:"index"`
						ID       string `json:"id"`
						Function struct {
							Name      string `json:"name"`
							Arguments string `json:"arguments"`
						} `json:"function"`
					} `json:"tool_calls"`
				} `json:"delta"`
				FinishReason *string `json:"finish_reason"`
			} `json:"choices"`
			Usage *struct {
				PromptTokens        int `json:"prompt_tokens"`
				CompletionTokens    int `json:"completion_tokens"`
				PromptCacheHit      int `json:"prompt_cache_hit_tokens"`
				PromptTokensDetails struct {
					CachedTokens int `json:"cached_tokens"`
				} `json:"prompt_tokens_details"`
			} `json:"usage"`
		}
		if err := json.Unmarshal(data, &chunk); err != nil {
			return nil
		}
		if len(chunk.Error) > 0 && string(chunk.Error) != "null" {
			return errors.New(providerError(data))
		}
		if u := chunk.Usage; u != nil {
			cached := max(u.PromptTokensDetails.CachedTokens, u.PromptCacheHit)
			msg.Usage.Input = u.PromptTokens - cached
			msg.Usage.CacheRead = cached
			msg.Usage.Output = u.CompletionTokens
			msg.Usage.TotalTokens = u.PromptTokens + u.CompletionTokens
		}
		for _, ch := range chunk.Choices {
			d := ch.Delta
			for _, r := range []*string{d.ReasoningContent, d.Reasoning} {
				if r != nil && *r != "" {
					appendText(&msg, true, *r)
					onDelta(Delta{Thinking: true, Text: *r})
					break
				}
			}
			if d.Content != nil && *d.Content != "" {
				appendText(&msg, false, *d.Content)
				onDelta(Delta{Text: *d.Content})
			}
			for _, tc := range d.ToolCalls {
				acc := calls[tc.Index]
				if acc == nil {
					acc = &callAcc{}
					calls[tc.Index] = acc
				}
				if tc.ID != "" {
					acc.id = tc.ID
				}
				if tc.Function.Name != "" {
					acc.name += tc.Function.Name
				}
				acc.args.WriteString(tc.Function.Arguments)
			}
			if ch.FinishReason != nil && *ch.FinishReason != "" {
				finish = *ch.FinishReason
			}
		}
		return nil
	})

	idx := make([]int, 0, len(calls))
	for i := range calls {
		idx = append(idx, i)
	}
	sort.Ints(idx)
	for _, i := range idx {
		c := calls[i]
		if c.id == "" {
			c.id = "call_" + randomID()
		}
		msg.Content = append(msg.Content, Block{Type: "toolCall", ID: c.id, Name: c.name, Arguments: parseArgs(c.args.String())})
	}
	if err != nil {
		fail(ctx, &msg, err)
		m.finish(&msg)
		return msg
	}
	switch finish {
	case "length":
		msg.StopReason = StopLength
	case "content_filter":
		msg.StopReason = StopError
		msg.ErrorMessage = "content filtered by the provider"
	default:
		msg.StopReason = StopDone
	}
	if len(calls) > 0 && msg.StopReason == StopDone {
		msg.StopReason = StopToolUse
	}
	m.finish(&msg)
	return msg
}

// convert writes the conversation as Chat Completions messages.
func (m *openaiModel) convert(req Request) []map[string]any {
	out := []map[string]any{}
	if req.System != "" {
		out = append(out, map[string]any{"role": "system", "content": req.System})
	}
	// Chat Completions takes no images in tool messages: they follow the batch of tool results as a user message.
	var images []map[string]any
	flush := func() {
		if len(images) == 0 {
			return
		}
		parts := append([]map[string]any{{"type": "text", "text": "Images from the tool results above:"}}, images...)
		out = append(out, map[string]any{"role": "user", "content": parts})
		images = nil
	}
	for _, msg := range req.Messages {
		if msg.Role != RoleToolResult {
			flush()
		}
		switch msg.Role {
		case RoleUser:
			text := msg.Text()
			if text == "" {
				continue
			}
			out = append(out, map[string]any{"role": "user", "content": text})
		case RoleAssistant:
			a := map[string]any{"role": "assistant", "content": nil}
			var text, thinking strings.Builder
			for _, b := range msg.Content {
				switch b.Type {
				case "text":
					if strings.TrimSpace(b.Text) != "" {
						text.WriteString(b.Text)
					}
				case "thinking":
					if strings.TrimSpace(b.Thinking) != "" {
						if thinking.Len() > 0 {
							thinking.WriteString("\n")
						}
						thinking.WriteString(b.Thinking)
					}
				}
			}
			if text.Len() > 0 {
				a["content"] = text.String()
			}
			if calls := msg.ToolCalls(); len(calls) > 0 {
				tcs := make([]map[string]any, len(calls))
				for i, c := range calls {
					tcs[i] = map[string]any{"id": c.ID, "type": "function", "function": map[string]any{"name": c.Name, "arguments": argsJSON(c.Arguments)}}
				}
				a["tool_calls"] = tcs
			}
			if m.deepseek {
				a["reasoning_content"] = thinking.String()
			}
			if a["content"] == nil && a["tool_calls"] == nil {
				continue
			}
			out = append(out, a)
		case RoleToolResult:
			text := msg.ResultText()
			if text == "" {
				text = "(no output)"
			}
			out = append(out, map[string]any{"role": "tool", "tool_call_id": msg.ToolCallID, "content": text})
			for _, im := range msg.Images() {
				images = append(images, map[string]any{"type": "image_url", "image_url": map[string]any{"url": "data:" + im.MimeType + ";base64," + im.Data}})
			}
		}
	}
	flush()
	return out
}

func hasToolHistory(msgs []Message) bool {
	for _, m := range msgs {
		if m.Role == RoleToolResult || (m.Role == RoleAssistant && len(m.ToolCalls()) > 0) {
			return true
		}
	}
	return false
}
