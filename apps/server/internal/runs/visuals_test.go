package runs

import (
	"strings"
	"testing"

	"orvia/internal/chat"
)

func TestVisualsPromptOnlyInWebConversations(t *testing.T) {
	const heading, budget = "## 可视化表达", `budget\":80`
	for _, tc := range []struct {
		name, kind, tools string
		want              bool
	}{
		{"on", "web", `["visuals"]`, true},
		{"off", "web", `[]`, false},
		{"feishu", "feishu_p2p", `["visuals"]`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, m := queued(t)
			execSQL(t, w.Pool, `update agents set tools = $1`, tc.tools)
			execSQL(t, w.Pool, `update conversations set kind = $1`, tc.kind)
			execSQL(t, w.Pool, `update user_messages set ui = '[{"values":{"budget":80},"shown":"合计 ¥25,400"}]'`)
			var models requestLog
			addDefaultModel(t, w, models.server(t).URL)
			work(t, w, m.ConversationID)
			assertState(t, w, lastRun(t, w, m.ConversationID), chat.RunSucceeded, 1)
			body := models.last()
			if strings.Contains(body, heading) != tc.want {
				t.Fatalf("prompt present = %v, want %v", !tc.want, tc.want)
			}
			if !strings.Contains(strings.ReplaceAll(body, " ", ""), budget) || !strings.Contains(body, "合计 ¥25,400") {
				t.Fatalf("the model was not told what the member changed: %s", body)
			}
		})
	}
}
