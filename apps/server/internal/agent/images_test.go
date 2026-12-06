package agent

import (
	"encoding/json"
	"strings"
	"testing"
)

func imageHistory() []Message {
	return []Message{
		UserMessage("看看这张图"),
		{Role: RoleAssistant, API: APIOpenAI, Content: Content{{Type: "toolCall", ID: "c1", Name: "view", Arguments: map[string]any{"path": "a.png"}}}, StopReason: StopToolUse},
		{Role: RoleToolResult, ToolCallID: "c1", ToolName: "view", Content: Content{{Type: "text", Text: "a.png"}, {Type: "image", MimeType: "image/png", Data: "AAAA"}}},
	}
}

func TestOpenAIImagesFollowToolResults(t *testing.T) {
	m := &openaiModel{}
	out := m.convert(Request{Messages: imageHistory()})
	if len(out) != 4 {
		t.Fatalf("want user, assistant, tool, user(images); got %d: %v", len(out), out)
	}
	if out[2]["role"] != "tool" || out[2]["content"] != "a.png" {
		t.Errorf("tool message: %v", out[2])
	}
	raw, _ := json.Marshal(out[3])
	if out[3]["role"] != "user" || !strings.Contains(string(raw), "data:image/png;base64,AAAA") {
		t.Errorf("image message: %s", raw)
	}
}

func TestAnthropicAndGoogleImages(t *testing.T) {
	a, _ := json.Marshal((&anthropicModel{}).convert(imageHistory()))
	if !strings.Contains(string(a), `"type":"image"`) || !strings.Contains(string(a), `"media_type":"image/png"`) {
		t.Errorf("anthropic: %s", a)
	}
	g, _ := json.Marshal((&googleModel{}).convert(imageHistory()))
	if !strings.Contains(string(g), `"inlineData":{"mimeType":"image/png","data":"AAAA"}`) {
		t.Errorf("google: %s", g)
	}
}

func TestStoredKeepsImages(t *testing.T) {
	m := imageHistory()[2]
	if s := m.Stored(); len(s.Images()) != 1 {
		t.Errorf("stored: %+v", s.Content)
	}
	w := WithoutImages([]Message{m})[0]
	if len(w.Images()) != 0 || w.Content[1].Type != "image" || w.Content[1].MimeType != "image/png" {
		t.Errorf("without images: %+v", w.Content)
	}
	if len(m.Images()) != 1 {
		t.Error("WithoutImages changed the original")
	}
	carrier := withSummary(Message{Role: RoleCompaction, Content: Content{{Type: "text", Text: "摘要"}}, Seq: 9}, []Message{m})
	if s := carrier[1].Stored(); len(s.Content) != 2 {
		t.Errorf("a tool result is not a carrier: %+v", s.Content)
	}
}
