package runs

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"orvia/internal/agent"
	"orvia/internal/files"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
)

func assertState(t *testing.T, w *Worker, runID string, want Status, ends int) {
	t.Helper()
	var got Status
	var n int
	if err := w.Pool.QueryRow(t.Context(), `select status, (select count(*) from live_events where run_id = $1 and data ? 'end') from runs where id=$1`, runID).Scan(&got, &n); err != nil {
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
			w, m := queued(t)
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
			work(t, w, m.ConversationID)
			id := lastRun(t, w, m.ConversationID)
			assertState(t, w, id, StatusFailed, 1)
			if n := calls.Load(); n != tc.calls {
				t.Fatalf("model calls=%d, want %d", n, tc.calls)
			}
			if reason := scalar(t, w.Pool, `select error from runs where id=$1`, id); !strings.Contains(reason, "reject_message") {
				t.Fatalf("run error=%s", reason)
			}
			if n := scalar(t, w.Pool, `select count(*)::text from live_events where run_id=$1 and data->'item'->>'kind'='tool'`, id); n != "0" {
				t.Fatal("tool executed")
			}
		})
	}
}

func TestFailureBeforeModel(t *testing.T) {
	for _, scenario := range []string{"load history", "unavailable model", "panic", "disabled while waiting"} {
		t.Run(scenario, func(t *testing.T) {
			w, m := queued(t)
			switch scenario {
			case "load history":
				addDefaultModel(t, w, "http://example.invalid")
				execSQL(t, w.Pool, `insert into messages(conversation_id,seq,role,data) values($1,1,'user','[]')`, m.ConversationID)
			case "panic":
				w.Models = nil
			case "disabled while waiting":
				execSQL(t, w.Pool, `update users set status='disabled' where id=$1`, m.UserID)
			}
			work(t, w, m.ConversationID)
			id := lastRun(t, w, m.ConversationID)
			assertState(t, w, id, StatusFailed, 1)
			if msg := notice(t, w.Pool, id); msg == "" || msg != scalar(t, w.Pool, `select user_error from runs where id=$1`, id) || (scenario == "disabled while waiting" && msg != disabledText) {
				t.Fatalf("error=%q", msg)
			}
			if got := outcome(t, w, m.ConversationID); got != "你好:accepted failed" {
				t.Fatal(got)
			}
		})
	}
}

// 建 run 和接收消息在同一个事务：没建成时消息还在等待，由任务重试。
func TestFailedStartKeepsTheMessageWaiting(t *testing.T) {
	w, m := queued(t)
	execSQL(t, w.Pool, `alter table live_events add constraint reject_run check (type <> 'run')`)
	if err := w.Work(t.Context(), job(m.ConversationID)); err == nil {
		t.Fatal("the job should be retried")
	}
	if got := outcome(t, w, m.ConversationID); got != "你好:pending" || scalar(t, w.Pool, `select count(*)::text from runs`) != "0" {
		t.Fatal(got)
	}
	if len(w.running) != 0 {
		t.Fatalf("still registered: %v", w.running)
	}
}

func TestFinishEnqueuesDeliveryWithTheRun(t *testing.T) {
	w, r := started(t)
	ctx := t.Context()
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
	assertState(t, w, r.ID, StatusRunning, 0)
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
	assertState(t, w, r.ID, StatusSucceeded, 1)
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
	w, r := started(t)
	_, err := w.Pool.Exec(t.Context(), `insert into runs(conversation_id,agent_id,user_id,status) values($1,$2,$3,'running')`, r.ConversationID, r.AgentID, r.UserID)
	if !db.UniqueViolation(err) {
		t.Fatalf("second running run: %v", err)
	}
}

func TestLeftoverRunEndsOnce(t *testing.T) {
	w, r := started(t)
	ctx := t.Context()
	execSQL(t, w.Pool, `alter table live_events add constraint reject_end check (not data ? 'end')`)
	if err := w.endLeftover(ctx, r.ConversationID); err == nil {
		t.Fatal("expected event write failure")
	}
	assertState(t, w, r.ID, StatusRunning, 0)
	execSQL(t, w.Pool, `alter table live_events drop constraint reject_end`)
	// 飞书会话里，机器人用一张新卡片回复原来的提问。
	execSQL(t, w.Pool, `update user_messages set feishu_message_id='om_ask' where run_id=$1`, r.ID)
	for range 2 {
		if err := w.endLeftover(ctx, r.ConversationID); err != nil {
			t.Fatal(err)
		}
	}
	assertState(t, w, r.ID, StatusFailed, 1)
	if args := jobArgs[FeishuReplyArgs](t, w.Pool, "feishu_reply"); args.ReplyTo != "om_ask" || args.CardID != "" || args.Text != errInterrupted.msg {
		t.Fatalf("args=%+v", args)
	}
	if err := w.fail(ctx, r, NewFeishuSink(newFakeFeishu(), w.Jobs, r.ID, "om_ask"), errInterrupted); err != nil {
		t.Fatal(err)
	}
	if n := countJobs(t, w.Pool, "feishu_reply"); n != 1 {
		t.Fatalf("an already failed run enqueued another delivery: %d", n)
	}
}
