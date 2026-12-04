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

func TestStoredDropsImageData(t *testing.T) {
	m := imageHistory()[2]
	s := m.Stored()
	if len(s.Images()) != 0 || s.Content[1].Type != "image" || s.Content[1].MimeType != "image/png" {
		t.Errorf("stored: %+v", s.Content)
	}
	if len(m.Images()) != 1 {
		t.Error("Stored changed the original")
	}
}
