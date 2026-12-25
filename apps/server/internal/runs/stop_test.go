package runs

import (
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"
	"uuid"

	"orvia/internal/access"
	"orvia/internal/auth"
	"orvia/internal/chat"
	"orvia/internal/platform/db/query"
	"orvia/internal/platform/notify"
	"orvia/internal/platform/queue"
)

// stopFixture 返回能发消息、能停止的接入层，和 worker 共用一个库。
func stopFixture(t *testing.T, w *Worker) *Enqueuer {
	t.Helper()
	jobs, err := queue.New(w.Pool, queue.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return NewEnqueuer(w.Pool, jobs, w.Notify, w.Feishu, access.New(w.Pool, w.Feishu), "")
}

func TestStopOnlyAffectsTheMembersOwnMessages(t *testing.T) {
	w, m := queued(t)
	conv := m.ConversationID
	ctx := t.Context()
	e := stopFixture(t, w)
	stopped := make(chan string, 10)
	w.Notify.Subscribe(notify.Abort, func(id string) { stopped <- id })
	go w.Notify.Run(ctx)
	if err := w.Notify.Ready(ctx); err != nil {
		t.Fatal(err)
	}

	// 测试不连飞书，读不到群成员，这时按「在这个群里问过」判断能不能打开。
	execSQL(t, w.Pool, `insert into feishu_app(app_id,secret,edition,agent_id) select 'cli','s','feishu',id from agents`)
	execSQL(t, w.Pool, `update conversations set kind='feishu_group', external_id='oc', user_id=null`)
	member := func(name string) *auth.User {
		id := scalar(t, w.Pool, `insert into users(name) values($1) returning id`, name)
		execSQL(t, w.Pool, `insert into feishu_accounts(user_id,app_id,open_id) values($1,'cli',$2)`, id, name)
		return &auth.User{ID: id, Name: name}
	}
	a, b, outsider := member("甲"), member("乙"), member("丙")
	execSQL(t, w.Pool, `update user_messages set user_id=$1, text='甲一'`, a.ID)
	r := begin(t, w, conv)
	ask(t, w, conv, a.ID, "甲二")
	ask(t, w, conv, b.ID, "乙一")
	stop := func(u *auth.User) bool {
		ok, err := e.Stop(ctx, u, conv)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}

	if stop(outsider) {
		t.Fatal("someone outside the group stopped a run")
	}
	if ok := stop(b); !ok || outcome(t, w, conv) != "甲一:accepted running, 甲二:pending, 乙一:cancelled" {
		t.Fatalf("after B stops: %s", outcome(t, w, conv))
	}
	if ok := stop(a); !ok || outcome(t, w, conv) != "甲一:accepted running, 甲二:cancelled, 乙一:cancelled" {
		t.Fatalf("after A stops: %s", outcome(t, w, conv))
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

	// 已取消的消息不再处理。
	if _, err := w.q.FinishRun(ctx, query.FinishRunParams{ID: r.ID, Status: string(chat.RunAborted)}); err != nil {
		t.Fatal(err)
	}
	if next, err := w.start(ctx, conv, uuid.New().String()); err != nil || next != nil {
		t.Fatalf("a cancelled message started: %+v %v", next, err)
	}
}

// 停止可能正好碰上开始执行，或正在接收追加的消息。无论谁先谁后，停止之前发的消息都不能再被处理。
func TestStopWhileStartingAndAccepting(t *testing.T) {
	w, m := queued(t)
	ctx := t.Context()
	e := stopFixture(t, w)
	go w.Notify.Run(ctx)
	if err := w.Notify.Ready(ctx); err != nil {
		t.Fatal(err)
	}
	// 一直调用工具的模型：每一步之后都会接收新消息。步数要多、每步要慢一点，保证停止之前 run 不会自己执行完。
	if _, err := w.Pool.Exec(ctx, "update agents set max_turns = 200"); err != nil {
		t.Fatal(err)
	}
	model := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		time.Sleep(20 * time.Millisecond)
		rw.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(rw, "data: "+`{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"name":"current_time","arguments":"{}"}}]},"finish_reason":"tool_calls"}]}`+"\n\ndata: [DONE]\n\n")
	}))
	t.Cleanup(model.Close)
	addDefaultModel(t, w, model.URL)
	me := &auth.User{ID: m.UserID, Name: "甲"}

	for i := range 24 {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			t.Parallel()
			conv := scalar(t, w.Pool, `insert into conversations(agent_id,kind,user_id,title) select agent_id,'web',$1,'t' from conversations where id=$2 returning id`, me.ID, m.ConversationID)
			send := func() {
				if id, err := e.EnqueueWeb(ctx, me, conv, WebMessage{Text: "问"}); err != nil || id == "" {
					t.Fatal(id, err)
				}
			}
			pause := func() { time.Sleep(rand.N(time.Duration(i+1) * 20 * time.Millisecond)) }
			send()
			done := make(chan error, 1)
			go func() { done <- w.Work(ctx, job(conv)) }()
			pause()
			send()
			pause()
			if ok, err := e.Stop(ctx, me, conv); err != nil || !ok {
				t.Fatal(ok, err)
			}
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			// 停止之前没被接收的消息已取消，被接收的，run 已停止。
			left := scalar(t, w.Pool, `select count(*) filter (where coalesce(r.status, m.status) not in ('aborted', 'cancelled')) || ' of ' || count(*)
 from user_messages m left join runs r on r.id = m.run_id where m.conversation_id = $1`, conv)
			if left != "0 of 2" {
				t.Fatalf("%s messages were not stopped", left)
			}
		})
	}
}
