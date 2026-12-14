package runs

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/riverqueue/river"

	"orvia/internal/agent"
	"orvia/internal/platform/db/query"
	"orvia/internal/platform/queue"
)

const droppedMark = "这张图片已从上下文移除"

func picture(i int) string {
	return base64.StdEncoding.EncodeToString(fmt.Appendf(nil, "picture-%02d", i))
}

// 存入一段看过 n 张图的会话历史：seq 1 为提问，第 i 张图（从 0 数）的工具结果 seq 为 2i+3，最后一条为助手回复。
func seedPictures(t *testing.T, w *Worker, r *run, n int) {
	t.Helper()
	q := w.q
	seq := 0
	add := func(m agent.Message) {
		seq++
		data, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		if err := q.InsertMessage(t.Context(), query.InsertMessageParams{TenantID: r.TenantID, ConversationID: r.ConversationID, Seq: int32(seq), Role: m.Role, Data: data}); err != nil {
			t.Fatal(err)
		}
	}
	add(agent.Message{Role: agent.RoleUser, Content: agent.Content{{Type: "text", Text: "看看这些图"}}})
	for i := range n {
		id := fmt.Sprintf("v%d", i)
		add(agent.Message{Role: agent.RoleAssistant, StopReason: agent.StopToolUse, Content: agent.Content{{Type: "toolCall", ID: id, Name: "view", Arguments: map[string]any{}}}})
		add(agent.Message{Role: agent.RoleToolResult, ToolCallID: id, ToolName: "view", Content: agent.Content{{Type: "text", Text: "p.png"}, {Type: "image", Data: picture(i), MimeType: "image/png"}}})
	}
	add(agent.Message{Role: agent.RoleAssistant, StopReason: agent.StopDone, Content: agent.Content{{Type: "text", Text: "看完了"}}})
}

type requestLog struct {
	mu     sync.Mutex
	bodies []string
}

func (l *requestLog) server(t *testing.T) *httptest.Server {
	s := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		body, _ := io.ReadAll(req.Body)
		l.mu.Lock()
		l.bodies = append(l.bodies, string(body))
		l.mu.Unlock()
		rw.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(rw, "data: "+`{"choices":[{"delta":{"content":"完成"},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
	}))
	t.Cleanup(s.Close)
	return s
}

func (l *requestLog) last() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.bodies[len(l.bodies)-1]
}

func TestImagePruneMovesWatermarkAndKeepsMessages(t *testing.T) {
	w, r := queuedRun(t)
	seedPictures(t, w, r, 21)
	stored := scalar(t, w.Pool, `select md5(string_agg(data::text, '|' order by seq)) from messages where conversation_id = $1`, r.ConversationID)
	var models requestLog
	addDefaultModel(t, w, r, models.server(t).URL)
	execSQL(t, w.Pool, `update models set vision = true where tenant_id = $1`, r.TenantID)

	if err := w.Work(t.Context(), &river.Job[queue.RunArgs]{Args: queue.RunArgs{RunID: r.ID}}); err != nil {
		t.Fatal(err)
	}
	assertState(t, w, r, StatusSucceeded, 1)
	// 21 张图保留最新 6 张（第 15–20 张），最后清理的是第 14 张，在 seq 31。
	if got := scalar(t, w.Pool, `select image_pruned_before_seq::text from conversations where id = $1`, r.ConversationID); got != "32" {
		t.Fatalf("watermark = %s", got)
	}
	if got := scalar(t, w.Pool, `select md5(string_agg(data::text, '|' order by seq)) from messages where conversation_id = $1 and seq <= 44`, r.ConversationID); got != stored {
		t.Fatal("stored messages were rewritten")
	}
	first := models.last()

	next, err := w.q.InsertRun(t.Context(), query.InsertRunParams{TenantID: r.TenantID, ConversationID: r.ConversationID, AgentID: r.AgentID, Prompt: "继续", Source: []byte(`{"type":"web"}`)})
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Work(t.Context(), &river.Job[queue.RunArgs]{Args: queue.RunArgs{RunID: next}}); err != nil {
		t.Fatal(err)
	}
	body := models.last()
	if strings.Contains(body, picture(14)) || !strings.Contains(body, picture(15)) || strings.Count(body, droppedMark) != 15 {
		t.Fatalf("next run sent old pictures: placeholders=%d", strings.Count(body, droppedMark))
	}
	if strings.Count(first, droppedMark) != 15 || strings.Contains(first, picture(14)) {
		t.Fatal("the first run did not send trimmed history")
	}
	if got := scalar(t, w.Pool, `select image_pruned_before_seq::text from conversations where id = $1`, r.ConversationID); got != "32" {
		t.Fatalf("watermark moved on the next run: %s", got)
	}
}

func TestImagePruneWriteFailureFailsRun(t *testing.T) {
	w, r := queuedRun(t)
	seedPictures(t, w, r, 21)
	var models requestLog
	addDefaultModel(t, w, r, models.server(t).URL)
	execSQL(t, w.Pool, `update models set vision = true where tenant_id = $1`, r.TenantID)
	execSQL(t, w.Pool, `alter table conversations add constraint reject_prune check (image_pruned_before_seq = 0)`)

	if err := w.Work(t.Context(), &river.Job[queue.RunArgs]{Args: queue.RunArgs{RunID: r.ID}}); err != nil {
		t.Fatal(err)
	}
	assertState(t, w, r, StatusFailed, 1)
	if len(models.bodies) != 0 {
		t.Fatalf("model called %d times", len(models.bodies))
	}
	if reason := scalar(t, w.Pool, `select error from runs where id = $1`, r.ID); !strings.Contains(reason, "reject_prune") {
		t.Fatalf("run error = %s", reason)
	}
}

func TestImageWatermarkOnlyMovesForward(t *testing.T) {
	w, r := queuedRun(t)
	advance := func(tenant string, before int) int64 {
		n, err := w.q.AdvanceImagePrunedBefore(t.Context(), query.AdvanceImagePrunedBeforeParams{TenantID: tenant, ID: r.ConversationID, BeforeSeq: int32(before)})
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := advance(r.TenantID, 30); n != 1 {
		t.Fatalf("rows = %d", n)
	}
	if n := advance(r.TenantID, 10); n != 1 {
		t.Fatalf("rows = %d", n)
	}
	other := scalar(t, w.Pool, `insert into tenants(slug,name) values ('other','other') returning id`)
	if n := advance(other, 50); n != 0 {
		t.Fatal("another tenant moved the watermark")
	}
	if got := scalar(t, w.Pool, `select image_pruned_before_seq::text from conversations where id = $1`, r.ConversationID); got != "30" {
		t.Fatalf("watermark = %s", got)
	}
}
