package runs

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/riverqueue/river"

	"orvia/internal/agent"
	"orvia/internal/connectors"
	"orvia/internal/files"
	"orvia/internal/models"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/dbtest"
	"orvia/internal/platform/db/query"
	"orvia/internal/platform/notify"
	"orvia/internal/platform/queue"
	"orvia/internal/sandbox"
)

func queuedRun(t *testing.T) (*Worker, *run) {
	t.Helper()
	pool := dbtest.Pool(t)
	tenant := scalar(t, pool, `insert into tenants(slug,name) values ('test','test') returning id`)
	ag := scalar(t, pool, `insert into agents(tenant_id,name,system_prompt,persona,tools) values ($1,'a','p','{}','["current_time"]') returning id`, tenant)
	conv := scalar(t, pool, `insert into conversations(tenant_id,agent_id,kind) values ($1,$2,'web') returning id`, tenant, ag)
	w := &Worker{Pool: pool, Notify: notify.New(pool), Models: models.New(pool, nil), Connectors: connectors.New(pool, nil, nil, ""), Sandbox: &sandbox.Service{}}
	w.Listen()
	id, err := w.q.InsertRun(t.Context(), query.InsertRunParams{TenantID: tenant, ConversationID: conv, AgentID: ag, Prompt: "你好", Source: []byte(`{"type":"web"}`)})
	if err != nil {
		t.Fatal(err)
	}
	r, err := w.load(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return w, r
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
	if err := w.Pool.QueryRow(t.Context(), `select status, (select count(*) from live_events where run_id = $1 and type = 'run_end') from runs where id=$1`, r.ID).Scan(&got, &n); err != nil {
		t.Fatal(err)
	}
	if got != want || n != ends {
		t.Fatalf("status=%s ends=%d, want %s/%d", got, n, want, ends)
	}
}

func addDefaultModel(t *testing.T, w *Worker, r *run, url string) {
	t.Helper()
	svc := scalar(t, w.Pool, `insert into model_services(tenant_id,name,provider,api,base_url) values ($1,'test','custom','openai',$2) returning id`, r.TenantID, url)
	execSQL(t, w.Pool, `insert into models(tenant_id,service_id,name,model,is_default) values ($1,$2,'test','test',true)`, r.TenantID, svc)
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
			addDefaultModel(t, w, r, server.URL)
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
			if n := scalar(t, w.Pool, `select count(*)::text from live_events where run_id=$1 and type='tool_start'`, r.ID); n != "0" {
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
				addDefaultModel(t, w, r, "http://example.invalid")
				execSQL(t, w.Pool, `insert into messages(tenant_id,conversation_id,seq,role,data) values($1,$2,1,'user','[]')`, r.TenantID, r.ConversationID)
			case "missing agent":
				r.AgentID = scalar(t, w.Pool, `select gen_random_uuid()::text`)
			case "start conflict":
				execSQL(t, w.Pool, `insert into runs(tenant_id,conversation_id,agent_id,status,prompt,source) values($1,$2,$3,'running','hi','{}')`, r.TenantID, r.ConversationID, r.AgentID)
			case "panic":
				w.Models = nil
			case "disabled member":
				id := scalar(t, w.Pool, `insert into users(tenant_id,name,status) values($1,'甲','disabled') returning id`, r.TenantID)
				r.UserID = &id
			}
			handled, err := w.execute(t.Context(), r)
			if err != nil || !handled {
				t.Fatalf("handled=%v err=%v", handled, err)
			}
			assertState(t, w, r, StatusFailed, 1)
			if msg := scalar(t, w.Pool, `select data->>'error' from live_events where run_id=$1 and type='run_end'`, r.ID); msg == "" || msg != scalar(t, w.Pool, `select user_error from runs where id=$1`, r.ID) || (scenario == "disabled member" && msg != disabledText) {
				t.Fatalf("error=%q", msg)
			}
		})
	}
}

type deliveryProbe struct {
	*WebSink
	deliver func()
}

func (s *deliveryProbe) Finish(context.Context, End) { s.deliver() }

func TestFinishCommitsBeforeDelivery(t *testing.T) {
	w, r := queuedRun(t)
	ctx := t.Context()
	if ok, err := w.start(ctx, r); err != nil || !ok {
		t.Fatalf("start: %v %v", ok, err)
	}
	web := NewWebSink(w.Pool, r.TenantID, r.ConversationID, r.ID)
	web.Event(agent.Event{Type: "text", Delta: "完成"}, nil)
	calls := 0
	sink := &deliveryProbe{web, func() {
		calls++
		assertState(t, w, r, StatusSucceeded, 1)
		if got := scalar(t, w.Pool, `select string_agg(type,',' order by id) from live_events where run_id=$1`, r.ID); got != "run_start,text,files,run_end" {
			t.Fatalf("events=%s", got)
		}
	}}
	fileID := scalar(t, w.Pool, `insert into files (tenant_id,conversation_id,run_id,source,path,version,name,mime_type,size,sha256,content)
 values($1,$2,$3,'output','outputs/r',1,'报告','text/plain',1,'digest','1') returning id`, r.TenantID, r.ConversationID, r.ID)
	delivered := []files.File{{ID: fileID, Name: "报告"}}
	execSQL(t, w.Pool, `alter table live_events add constraint reject_end check (type <> 'run_end')`)
	if err := w.finish(ctx, r, sink, agent.RunResult{}, delivered); err == nil {
		t.Fatal("expected event write failure")
	}
	assertState(t, w, r, StatusRunning, 0)
	if got := scalar(t, w.Pool, `select count(*)::text from live_events where run_id=$1 and type='files'`, r.ID); got != "0" || calls != 0 {
		t.Fatalf("files=%s deliveries=%d", got, calls)
	}
	if got := scalar(t, w.Pool, `select delivered::text from files where id=$1`, fileID); got != "false" {
		t.Fatalf("file delivery survived rollback: %s", got)
	}
	execSQL(t, w.Pool, `alter table live_events drop constraint reject_end`)
	if err := w.finish(ctx, r, sink, agent.RunResult{}, delivered); err != nil {
		t.Fatal(err)
	}
	if err := w.finish(ctx, r, sink, agent.RunResult{}, delivered); err == nil {
		t.Fatal("duplicate finish succeeded")
	}
	assertState(t, w, r, StatusSucceeded, 1)
	if calls != 1 {
		t.Fatalf("deliveries=%d", calls)
	}
}

func TestOneRunningPerConversation(t *testing.T) {
	w, r := queuedRun(t)
	if ok, err := w.start(t.Context(), r); err != nil || !ok {
		t.Fatalf("start: %v %v", ok, err)
	}
	_, err := w.Pool.Exec(t.Context(), `insert into runs(tenant_id,conversation_id,agent_id,status,prompt,source) values($1,$2,$3,'running','hi','{}')`, r.TenantID, r.ConversationID, r.AgentID)
	if !db.UniqueViolation(err) {
		t.Fatalf("second running run: %v", err)
	}
}

func TestInterruptedIsIdempotent(t *testing.T) {
	w, r := queuedRun(t)
	if ok, err := w.start(t.Context(), r); err != nil || !ok {
		t.Fatalf("start: %v %v", ok, err)
	}
	execSQL(t, w.Pool, `alter table live_events add constraint reject_end check (type <> 'run_end')`)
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
}
