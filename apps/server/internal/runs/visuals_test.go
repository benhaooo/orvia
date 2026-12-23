package runs

import (
	"strings"
	"testing"

	"github.com/riverqueue/river"

	"orvia/internal/platform/queue"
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
			w, r := queuedRun(t)
			execSQL(t, w.Pool, `update agents set tools = $2 where id = $1`, r.AgentID, tc.tools)
			execSQL(t, w.Pool, `update conversations set kind = $2 where id = $1`, r.ConversationID, tc.kind)
			execSQL(t, w.Pool, `update runs set source = '{"type":"web","ui":[{"values":{"budget":80},"shown":"合计 ¥25,400"}]}' where id = $1`, r.ID)
			var models requestLog
			addDefaultModel(t, w, models.server(t).URL)
			if err := w.Work(t.Context(), &river.Job[queue.RunArgs]{Args: queue.RunArgs{RunID: r.ID}}); err != nil {
				t.Fatal(err)
			}
			assertState(t, w, r, StatusSucceeded, 1)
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
