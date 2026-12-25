package runs

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/riverqueue/river"

	"orvia/internal/agent"
	"orvia/internal/connectors"
	"orvia/internal/feishu"
	"orvia/internal/files"
	"orvia/internal/models"
	"orvia/internal/platform/crypto"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/dbtest"
	"orvia/internal/platform/db/query"
	"orvia/internal/platform/notify"
	"orvia/internal/platform/queue"
	"orvia/internal/sandbox"
	"orvia/internal/tasks"
)

func queuedRun(t *testing.T) (*Worker, *run) {
	t.Helper()
	pool := dbtest.Pool(t)
	ag := scalar(t, pool, `insert into agents(name,system_prompt,persona,tools) values ('a','p','{}','["current_time"]') returning id`)
	conv := scalar(t, pool, `insert into conversations(agent_id,kind) values ($1,'web') returning id`, ag)
	box := crypto.New("test")
	fs := feishu.NewService(pool, box)
	jobs, err := queue.New(pool, queue.Options{})
	if err != nil {
		t.Fatal(err)
	}
	w := &Worker{Pool: pool, Notify: notify.New(pool), Models: models.New(pool, nil), Connectors: connectors.New(pool, box, fs, ""), Sandbox: &sandbox.Service{}, Feishu: fs, Tasks: tasks.New(pool), Jobs: jobs.Client}
	w.Listen()
	row, err := w.q.InsertRun(t.Context(), query.InsertRunParams{ConversationID: conv, AgentID: ag, Prompt: "你好", Source: []byte(`{"type":"web"}`)})
	if err != nil {
		t.Fatal(err)
	}
	return w, newRun(row)
}

func execSQL(t *testing.T, pool *db.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

func assertState(t *testing.T, w *Worker, r *run, want Status, ends int) {
	t.Helper()
	var got Status
	var n int
	if err := w.Pool.QueryRow(t.Context(), `select status, (select count(*) from live_events where run_id = $1 and data ? 'end') from runs where id=$1`, r.ID).Scan(&got, &n); err != nil {
		t.Fatal(err)
	}
	if got != want || n != ends {
		t.Fatalf("status=%s ends=%d, want %s/%d", got, n, want, ends)
	}
}

// notice 返回 run 结束时推送给网页的提示。
func notice(t *testing.T, pool *db.Pool, runID string) string {
	t.Helper()
	return scalar(t, pool, `select data->'item'->>'text' from live_events where run_id=$1 and data->'item'->>'kind'='notice'`, runID)
}

func addDefaultModel(t *testing.T, w *Worker, url string) {
	t.Helper()
	svc := scalar(t, w.Pool, `insert into model_services(name,provider,api,base_url) values ('test','custom','openai',$1) returning id`, url)
	execSQL(t, w.Pool, `insert into models(service_id,name,model,is_default) values ($1,'test','test',true)`, svc)
}

func TestWorkerFailsOnMessageWrite(t *testing.T) {
	for _, tc := range []struct {
		name, role, reply string
		calls             int32
	}{
		{"user", agent.RoleUser, `{"content":"完成"}`, 0},
		{"assistant tool call", agent.RoleAssistant, `{"tool_calls":[{"index":0,"id":"c1","function":{"name":"current_time","arguments":"{}"}}]}`, 1},
		{"final assistant", agent.RoleAssistant, `{"content":"完成"}`, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, r := queuedRun(t)
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
				calls.Add(1)
				reason := "stop"
				if tc.name == "assistant tool call" {
					reason = "tool_calls"
				}
				rw.Header().Set("Content-Type", "text/event-stream")
				_, _ = fmt.Fprintf(rw, "data: {\"choices\":[{\"delta\":%s,\"finish_reason\":%q}]}\n\ndata: [DONE]\n\n", tc.reply, reason)
			}))
			defer server.Close()
			addDefaultModel(t, w, server.URL)
			if tc.role == agent.RoleUser {
				execSQL(t, w.Pool, `alter table messages add constraint reject_message check (role <> 'user')`)
			} else {
				execSQL(t, w.Pool, `alter table messages add constraint reject_message check (role <> 'assistant')`)
			}
			if err := w.Work(t.Context(), &river.Job[queue.RunArgs]{Args: queue.RunArgs{RunID: r.ID}}); err != nil {
				t.Fatal(err)
			}
			assertState(t, w, r, StatusFailed, 1)
			if n := calls.Load(); n != tc.calls {
				t.Fatalf("model calls=%d, want %d", n, tc.calls)
			}
			if reason := scalar(t, w.Pool, `select error from runs where id=$1`, r.ID); !strings.Contains(reason, "reject_message") {
				t.Fatalf("run error=%s", reason)
			}
			if n := scalar(t, w.Pool, `select count(*)::text from live_events where run_id=$1 and data->'item'->>'kind'='tool'`, r.ID); n != "0" {
				t.Fatal("tool executed")
			}
		})
	}
}

func TestFailureBeforeModel(t *testing.T) {
	for _, scenario := range []string{"load conversation", "load history", "missing agent", "unavailable model", "start conflict", "panic", "disabled member"} {
		t.Run(scenario, func(t *testing.T) {
			w, r := queuedRun(t)
			switch scenario {
			case "load conversation":
				execSQL(t, w.Pool, `alter table conversations rename column kind to hidden_kind`)
			case "load history":
				addDefaultModel(t, w, "http://example.invalid")
				execSQL(t, w.Pool, `insert into messages(conversation_id,seq,role,data) values($1,1,'user','[]')`, r.ConversationID)
			case "missing agent":
				r.AgentID = scalar(t, w.Pool, `select gen_random_uuid()::text`)
			case "start conflict":
				execSQL(t, w.Pool, `insert into runs(conversation_id,agent_id,status,prompt,source) values($1,$2,'running','hi','{}')`, r.ConversationID, r.AgentID)
			case "panic":
				w.Models = nil
			case "disabled member":
				id := scalar(t, w.Pool, `insert into users(name,status) values('甲','disabled') returning id`)
				r.UserID = &id
			}
			handled, err := w.execute(t.Context(), r)
			if err != nil || !handled {
				t.Fatalf("handled=%v err=%v", handled, err)
			}
			assertState(t, w, r, StatusFailed, 1)
			if msg := notice(t, w.Pool, r.ID); msg == "" || msg != scalar(t, w.Pool, `select user_error from runs where id=$1`, r.ID) || (scenario == "disabled member" && msg != disabledText) {
				t.Fatalf("error=%q", msg)
			}
			// 不管开始之前还是之后失败，网页上的消息都不再等待。
			if got := scalar(t, w.Pool, `select data->'item'->>'runId' from live_events where run_id=$1 and data->'item'->>'kind'='user'`, r.ID); got != r.ID {
				t.Fatalf("message handled by %s", got)
			}
		})
	}
}

func TestFinishEnqueuesDeliveryWithTheRun(t *testing.T) {
	w, r := queuedRun(t)
	ctx := t.Context()
	r.Source = Source{Type: SourceFeishu, MessageID: "om_ask"}
	if ok, err := w.start(ctx, r); err != nil || !ok {
		t.Fatalf("start: %v %v", ok, err)
	}
	web := NewWebSink(w.Pool, r.ConversationID, r.ID)
	web.Event(agent.Event{Type: "text", Delta: "完成"}, nil)
	card := NewFeishuSink(newFakeFeishu(), w.Jobs, r.ID, "om_ask")
	card.cardID = "om_card"
	sink := TeeSink{card, web}
	fileID := scalar(t, w.Pool, `insert into files (conversation_id,run_id,source,path,version,name,mime_type,size,sha256,content)
 values($1,$2,'output','outputs/r',1,'报告','text/plain',1,'digest','1') returning id`, r.ConversationID, r.ID)
	delivered := []files.File{{ID: fileID, Name: "报告"}}
	res := agent.RunResult{Text: "完成"}
	execSQL(t, w.Pool, `alter table live_events add constraint reject_end check (not data ? 'end')`)
	if err := w.finish(ctx, r, sink, res, delivered); err == nil {
		t.Fatal("expected event write failure")
	}
	assertState(t, w, r, StatusRunning, 0)
	if got := scalar(t, w.Pool, `select count(*)::text from live_events where run_id=$1 and data->'item'->>'kind'='files'`, r.ID); got != "0" || countJobs(t, w.Pool, "feishu_reply") != 0 {
		t.Fatalf("files=%s, delivery enqueued despite rollback", got)
	}
	if got := scalar(t, w.Pool, `select delivered::text from files where id=$1`, fileID); got != "false" {
		t.Fatalf("file delivery survived rollback: %s", got)
	}
	execSQL(t, w.Pool, `alter table live_events drop constraint reject_end`)
	if err := w.finish(ctx, r, sink, res, delivered); err != nil {
		t.Fatal(err)
	}
	if err := w.finish(ctx, r, sink, res, delivered); err == nil {
		t.Fatal("duplicate finish succeeded")
	}
	assertState(t, w, r, StatusSucceeded, 1)
	if n := countJobs(t, w.Pool, "feishu_reply"); n != 1 {
		t.Fatalf("deliveries=%d", n)
	}

	// 进程在交付前崩溃：新进程只凭队列里的任务完成交付，不需要执行时的内存状态。
	args := jobArgs[FeishuReplyArgs](t, w.Pool, "feishu_reply")
	f := newFakeFeishu()
	worker := &FeishuReplyWorker{Feishu: f, Queries: query.New(w.Pool)}
	if err := worker.Work(ctx, deliveryJob(args, 1)); err != nil {
		t.Fatal(err)
	}
	if got := f.delivered(); got != "patch om_card|reply_file "+r.ID+":file0" || !strings.Contains(f.patches["om_card"], "完成") {
		t.Fatalf("delivered=%s card=%s", got, f.patches["om_card"])
	}
}

func TestOneRunningPerConversation(t *testing.T) {
	w, r := queuedRun(t)
	if ok, err := w.start(t.Context(), r); err != nil || !ok {
		t.Fatalf("start: %v %v", ok, err)
	}
	_, err := w.Pool.Exec(t.Context(), `insert into runs(conversation_id,agent_id,status,prompt,source) values($1,$2,'running','hi','{}')`, r.ConversationID, r.AgentID)
	if !db.UniqueViolation(err) {
		t.Fatalf("second running run: %v", err)
	}
}

func TestInterruptedIsIdempotent(t *testing.T) {
	w, r := queuedRun(t)
	if ok, err := w.start(t.Context(), r); err != nil || !ok {
		t.Fatalf("start: %v %v", ok, err)
	}
	execSQL(t, w.Pool, `alter table live_events add constraint reject_end check (not data ? 'end')`)
	if err := w.interrupted(t.Context(), r); err == nil {
		t.Fatal("expected event write failure")
	}
	assertState(t, w, r, StatusRunning, 0)
	execSQL(t, w.Pool, `alter table live_events drop constraint reject_end`)
	if err := w.interrupted(t.Context(), r); err != nil {
		t.Fatal(err)
	}
	r.Source.Type = SourceFeishu
	if err := w.interrupted(t.Context(), r); err != nil {
		t.Fatal(err)
	}
	assertState(t, w, r, StatusFailed, 1)
	if n := countJobs(t, w.Pool, "feishu_reply"); n != 0 {
		t.Fatalf("an already failed run enqueued %d deliveries", n)
	}
}
