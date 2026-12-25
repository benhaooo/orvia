package runs

import (
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/riverqueue/river"

	"orvia/internal/access"
	"orvia/internal/auth"
	"orvia/internal/platform/db/query"
	"orvia/internal/platform/notify"
	"orvia/internal/platform/queue"
)

// stopFixture 返回能发消息、能停止的接入层，和 queuedRun 的 worker 共用一个库。
func stopFixture(t *testing.T, w *Worker) *Enqueuer {
	t.Helper()
	jobs, err := queue.New(w.Pool, queue.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return NewEnqueuer(w.Pool, jobs, w.Notify, w.Feishu, access.New(w.Pool, w.Feishu))
}

func TestStopOnlyAffectsTheMembersOwnMessages(t *testing.T) {
	w, r := queuedRun(t)
	ctx := t.Context()
	e := stopFixture(t, w)
	stopped := make(chan string, 10)
	w.Notify.Subscribe(notify.Abort, func(id string) { stopped <- id })
	go w.Notify.Run(ctx)
	if err := w.Notify.Ready(ctx); err != nil {
		t.Fatal(err)
	}

	// 测试不连飞书，读不到群成员，这时按「在这个群里问过」判断能不能打开。
	execSQL(t, w.Pool, `insert into feishu_app(app_id,secret,edition,agent_id) values('cli','s','feishu',$1)`, r.AgentID)
	execSQL(t, w.Pool, `update conversations set kind='feishu_group', external_id='oc' where id=$1`, r.ConversationID)
	member := func(name string) *auth.User {
		id := scalar(t, w.Pool, `insert into users(name) values($1) returning id`, name)
		execSQL(t, w.Pool, `insert into feishu_accounts(user_id,app_id,open_id) values($1,'cli',$2)`, id, name)
		return &auth.User{ID: id, Name: name}
	}
	a, b, outsider := member("甲"), member("乙"), member("丙")
	message := func(u *auth.User) *run {
		row, err := w.q.InsertRun(ctx, query.InsertRunParams{ConversationID: r.ConversationID, AgentID: r.AgentID, UserID: &u.ID, Prompt: "问", Source: []byte(`{"type":"feishu"}`)})
		if err != nil {
			t.Fatal(err)
		}
		return newRun(row)
	}
	execSQL(t, w.Pool, `update runs set user_id=$2 where id=$1`, r.ID, a.ID)
	waitingA, waitingB := message(a), message(b)
	if ok, err := w.start(ctx, r); err != nil || !ok {
		t.Fatal(ok, err)
	}
	status := func(r *run) Status { return Status(scalar(t, w.Pool, `select status from runs where id=$1`, r.ID)) }
	stop := func(u *auth.User) bool {
		ok, err := e.Stop(ctx, u, r.ConversationID)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}

	if stop(outsider) {
		t.Fatal("someone outside the group stopped a run")
	}
	if !stop(b) || status(waitingB) != StatusAborted || status(waitingA) != StatusQueued {
		t.Fatalf("after B stops: A's message %s, B's %s", status(waitingA), status(waitingB))
	}
	if !stop(a) || status(waitingA) != StatusAborted {
		t.Fatalf("after A stops: A's message %s", status(waitingA))
	}
	// 通知按发出的先后到达：第一个就是甲的，说明乙停止时没有发。
	select {
	case id := <-stopped:
		if id != r.ID {
			t.Fatalf("stopped %s, want %s", id, r.ID)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("A's running reply was not stopped")
	}
	select {
	case id := <-stopped:
		t.Fatalf("also stopped %s", id)
	default:
	}
	if got := scalar(t, w.Pool, `select string_agg(data->'item'->>'status', ',') from live_events where data->'item'->>'kind'='user' and run_id is null`); got != "cancelled,cancelled" {
		t.Fatal(got)
	}

	// 停止之后不能再启动，也不能再改成别的状态。
	if ok, err := w.start(ctx, waitingB); err != nil || ok {
		t.Fatalf("a stopped message started: %v %v", ok, err)
	}
	if ok, err := w.fail(ctx, waitingB, nil, "x", "x"); err != nil || ok || status(waitingB) != StatusAborted {
		t.Fatalf("a stopped message failed: %v %v %s", ok, err, status(waitingB))
	}
}

// 停止可能正好碰上开始执行，或正在并入新消息。无论谁先谁后，停止之前发的消息都不能再被处理。
func TestStopWhileStartingAndMerging(t *testing.T) {
	w, r := queuedRun(t)
	ctx := t.Context()
	e := stopFixture(t, w)
	go w.Notify.Run(ctx)
	if err := w.Notify.Ready(ctx); err != nil {
		t.Fatal(err)
	}
	// 一直调用工具的模型：每一步之后都会并入新消息，不停止就一直执行到步数用完。
	model := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		rw.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(rw, "data: "+`{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"name":"current_time","arguments":"{}"}}]},"finish_reason":"tool_calls"}]}`+"\n\ndata: [DONE]\n\n")
	}))
	t.Cleanup(model.Close)
	addDefaultModel(t, w, model.URL)
	me := &auth.User{ID: scalar(t, w.Pool, `insert into users(name) values('甲') returning id`), Name: "甲"}

	for i := range 24 {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			t.Parallel()
			conv := scalar(t, w.Pool, `insert into conversations(agent_id,kind,user_id,title) values($1,'web',$2,'t') returning id`, r.AgentID, me.ID)
			send := func() string {
				id, err := e.EnqueueWeb(ctx, me, conv, WebMessage{Text: "问"})
				if err != nil {
					t.Fatal(err)
				}
				return id
			}
			pause := func() { time.Sleep(rand.N(time.Duration(i+1) * 20 * time.Millisecond)) }
			first := send()
			done := make(chan error, 1)
			go func() { done <- w.Work(ctx, &river.Job[queue.RunArgs]{Args: queue.RunArgs{RunID: first}}) }()
			pause()
			send()
			pause()
			if ok, err := e.Stop(ctx, me, conv); err != nil || !ok {
				t.Fatal(ok, err)
			}
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			got := scalar(t, w.Pool, `select string_agg(coalesce(lead.status, m.status), ',') from runs m left join runs lead on lead.id = m.merged_into where m.conversation_id = $1`, conv)
			if got != "aborted,aborted" {
				t.Fatal(got)
			}
		})
	}
}
