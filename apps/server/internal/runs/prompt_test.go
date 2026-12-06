package runs

import (
	"strings"
	"testing"
	"time"
)

func TestRunContextNamesWhereTheConversationIs(t *testing.T) {
	for kind, want := range map[string]string{
		"web":          "当前对话：网页",
		"feishu_p2p":   "当前对话：飞书单聊",
		"feishu_group": "当前对话：飞书群聊",
	} {
		got := RunContext(kind, "张三", nil)
		if !strings.Contains(got, want) {
			t.Errorf("%s: %q does not contain %q", kind, got, want)
		}
		// Who speaks in a group changes from message to message: it goes in the messages, not here.
		if strings.Contains(got, "张三") == (kind == "feishu_group") {
			t.Errorf("%s: speaker in system prompt: %q", kind, got)
		}
	}
}

func TestStamp(t *testing.T) {
	if got := Stamp(time.Date(2026, 12, 5, 10, 43, 27, 0, time.UTC)); got != "[2026/12/5 周六 18:43] " {
		t.Errorf("stamp = %q", got)
	}
}
