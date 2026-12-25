package runs

import (
	"strings"
	"testing"
	"time"

	"orvia/internal/chat"
	"orvia/internal/tasks"
)

func TestRunContextNamesWhereTheConversationIs(t *testing.T) {
	for kind, want := range map[chat.Kind]string{
		chat.KindWeb:         "当前对话：网页",
		chat.KindFeishuP2P:   "当前对话：飞书单聊",
		chat.KindFeishuGroup: "当前对话：飞书群聊",
	} {
		got := RunContext(kind, "张三", nil)
		if !strings.Contains(got, want) {
			t.Errorf("%s: %q does not contain %q", kind, got, want)
		}
		// 群聊中每次发言的人都可能不同，发言人信息应放在消息里，不能写进固定的 system prompt。
		if strings.Contains(got, "张三") == (kind == chat.KindFeishuGroup) {
			t.Errorf("%s: speaker in system prompt: %q", kind, got)
		}
	}
}

func TestRunContextSaysWhereTheResultGoes(t *testing.T) {
	chatID, name := "oc_1", "周报群"
	for want, target := range map[string]tasks.Target{
		"结果只留在网页。":      {DeliverTo: tasks.DeliverWeb},
		"结果发到飞书私聊。":     {DeliverTo: tasks.DeliverDM},
		"结果发到飞书群「周报群」。": {DeliverTo: tasks.DeliverGroup, ChatID: &chatID, ChatName: &name},
	} {
		if got := RunContext(chat.KindScheduled, "张三", &tasks.Task{Target: target}); !strings.Contains(got, want) {
			t.Errorf("%q does not contain %q", got, want)
		}
	}
}

func TestStamp(t *testing.T) {
	if got := Stamp(time.Date(2026, 12, 5, 10, 43, 27, 0, time.UTC)); got != "[2026/12/5 周六 18:43] " {
		t.Errorf("stamp = %q", got)
	}
}
