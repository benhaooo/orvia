package agent

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
)

// googleModel speaks the Gemini API (generativelanguage.googleapis.com, and vendors that offer the same API).
type googleModel struct{ modelInfo }

type geminiPart struct {
	Text             string          `json:"text,omitempty"`
	Thought          bool            `json:"thought,omitempty"`
	ThoughtSignature string          `json:"thoughtSignature,omitempty"`
	FunctionCall     *geminiCall     `json:"functionCall,omitempty"`
	FunctionResponse *geminiResponse `json:"functionResponse,omitempty"`
	InlineData       *geminiBlob     `json:"inlineData,omitempty"`
}

type geminiBlob struct {
	MimeType string `json:"mimeType"`
	Data     string `json:"data"`
}

type geminiCall struct {
	ID   string         `json:"id,omitempty"`
	Name string         `json:"name"`
	Args map[string]any `json:"args"`
}

type geminiResponse struct {
	ID       string         `json:"id,omitempty"`
	Name     string         `json:"name"`
	Response map[string]any `json:"response"`
}

type geminiContent struct {
	Role  string       `json:"role"`
	Parts []geminiPart `json:"parts"`
}

func (m *googleModel) Stream(ctx context.Context, req Request, onDelta func(Delta)) Message {
	msg := m.newMessage()
	body := map[string]any{"contents": m.convert(req.Messages)}
	if req.System != "" {
		body["systemInstruction"] = map[string]any{"parts": []map[string]any{{"text": req.System}}}
	}
	if len(req.Tools) > 0 {
		decls := make([]map[string]any, len(req.Tools))
		for i, t := range req.Tools {
			decls[i] = map[string]any{"name": t.Name, "description": t.Description, "parametersJsonSchema": t.Parameters}
		}
		body["tools"] = []map[string]any{{"functionDeclarations": decls}}
	}
	if m.maxTokens > 0 {
		body["generationConfig"] = map[string]any{"maxOutputTokens": m.maxTokens}
	}

	u := m.baseURL + "/models/" + url.PathEscape(m.model) + ":streamGenerateContent?alt=sse"
	res, err := post(ctx, u, map[string]string{"x-goog-api-key": m.apiKey}, body)
	if err != nil {
		fail(ctx, &msg, err)
		return msg
	}
	defer res.Body.Close()

	finish := ""
	calls := 0
	err = readSSE(res.Body, func(_ string, data []byte) error {
		var chunk struct {
			Candidates []struct {
				Content struct {
					Parts []geminiPart `json:"parts"`
				} `json:"content"`
				FinishReason string `json:"finishReason"`
			} `json:"candidates"`
			UsageMetadata *struct {
				PromptTokenCount        int `json:"promptTokenCount"`
				CandidatesTokenCount    int `json:"candidatesTokenCount"`
				ThoughtsTokenCount      int `json:"thoughtsTokenCount"`
				CachedContentTokenCount int `json:"cachedContentTokenCount"`
				TotalTokenCount         int `json:"totalTokenCount"`
			} `json:"usageMetadata"`
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal(data, &chunk); err != nil {
			return nil
		}
		if chunk.Error != nil {
			return errors.New(chunk.Error.Message)
		}
		if um := chunk.UsageMetadata; um != nil {
			msg.Usage.Input = um.PromptTokenCount - um.CachedContentTokenCount
			msg.Usage.CacheRead = um.CachedContentTokenCount
			msg.Usage.Output = um.CandidatesTokenCount + um.ThoughtsTokenCount
			msg.Usage.TotalTokens = um.TotalTokenCount
		}
		if len(chunk.Candidates) == 0 {
			return nil
		}
		c := chunk.Candidates[0]
		for _, p := range c.Content.Parts {
			switch {
			case p.FunctionCall != nil:
				calls++
				id := p.FunctionCall.ID
				if id == "" {
					id = "call_" + randomID()
				}
				args := p.FunctionCall.Args
				if args == nil {
					args = map[string]any{}
				}
				msg.Content = append(msg.Content, Block{Type: "toolCall", ID: id, Name: p.FunctionCall.Name, Arguments: args, ThoughtSignature: p.ThoughtSignature})
			case p.Thought:
				if p.Text != "" {
					appendText(&msg, true, p.Text)
					onDelta(Delta{Thinking: true, Text: p.Text})
				}
				if n := len(msg.Content); p.ThoughtSignature != "" && n > 0 && msg.Content[n-1].Type == "thinking" {
					msg.Content[n-1].ThinkingSignature = p.ThoughtSignature
				}
			case p.Text != "":
				appendText(&msg, false, p.Text)
				onDelta(Delta{Text: p.Text})
			}
		}
		if c.FinishReason != "" {
			finish = c.FinishReason
		}
		return nil
	})
	if err != nil {
		fail(ctx, &msg, err)
		m.finish(&msg)
		return msg
	}
	switch {
	case calls > 0:
		msg.StopReason = StopToolUse
	case finish == "MAX_TOKENS":
		msg.StopReason = StopLength
	case finish == "" || finish == "STOP" || finish == "FINISH_REASON_UNSPECIFIED":
		msg.StopReason = StopDone
	default:
		msg.StopReason = StopError
		msg.ErrorMessage = "stopped by the provider: " + finish
	}
	m.finish(&msg)
	return msg
}

// convert writes the conversation as Gemini contents; consecutive turns of the same role are merged.
func (m *googleModel) convert(msgs []Message) []geminiContent {
	var out []geminiContent
	add := func(role string, parts []geminiPart) {
		if len(parts) == 0 {
			return
		}
		if n := len(out); n > 0 && out[n-1].Role == role {
			out[n-1].Parts = append(out[n-1].Parts, parts...)
			return
		}
		out = append(out, geminiContent{Role: role, Parts: parts})
	}
	for _, msg := range msgs {
		switch msg.Role {
		case RoleUser:
			if t := msg.Text(); t != "" {
				add("user", []geminiPart{{Text: t}})
			}
		case RoleAssistant:
			sameAPI := msg.API == APIGoogle
			var parts []geminiPart
			for _, b := range msg.Content {
				switch b.Type {
				case "text":
					if b.Text != "" {
						parts = append(parts, geminiPart{Text: b.Text})
					}
				case "toolCall":
					args := b.Arguments
					if args == nil {
						args = map[string]any{}
					}
					p := geminiPart{FunctionCall: &geminiCall{Name: b.Name, Args: args}}
					if sameAPI {
						p.FunctionCall.ID = b.ID
						p.ThoughtSignature = b.ThoughtSignature
					}
					parts = append(parts, p)
				}
			}
			add("model", parts)
		case RoleToolResult:
			resp := map[string]any{"output": msg.ResultText()}
			if msg.IsError {
				resp = map[string]any{"error": msg.ResultText()}
			}
			parts := []geminiPart{{FunctionResponse: &geminiResponse{Name: msg.ToolName, Response: resp}}}
			for _, im := range msg.Images() {
				parts = append(parts, geminiPart{InlineData: &geminiBlob{MimeType: im.MimeType, Data: im.Data}})
			}
			add("user", parts)
		}
	}
	return out
}

func randomID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
