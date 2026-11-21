package runs

import (
	"strings"
	"testing"
	"time"
)

func TestRunContextNamesWhereTheConversationIs(t *testing.T) {
	now := time.Date(2026, 11, 21, 3, 0, 0, 0, time.UTC)
	for kind, want := range map[string]string{
		"web":          "当前对话：网页",
		"feishu_p2p":   "当前对话：飞书单聊",
		"feishu_group": "当前对话：飞书群聊",
	} {
		if got := RunContext(kind, now, "张三", nil); !strings.Contains(got, want) {
			t.Errorf("%s: %q does not contain %q", kind, got, want)
		}
	}
}
