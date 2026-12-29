package runs

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"orvia/internal/chat"
	"orvia/internal/platform/db/query"
	"orvia/internal/platform/queue"
)

// expiring 是由测试决定何时超时的 context。真的限时会把准备数据库的时间也算进去，数据库慢时还没调用模型就超时了。
type expiring struct {
	context.Context
	done chan struct{}
}

func newExpiring(t *testing.T) (ctx context.Context, expire func()) {
	t.Helper()
	c := expiring{t.Context(), make(chan struct{})}
	expire = sync.OnceFunc(func() { close(c.done) })
	// 测试中途失败时也要结束任务，否则关闭模型服务时会一直等它断开。
	context.AfterFunc(t.Context(), expire)
	return c, expire
}

func (c expiring) Done() <-chan struct{} { return c.done }

func (c expiring) Err() error {
	select {
	case <-c.done:
		return context.DeadlineExceeded
	default:
		return nil
	}
}

// replying 用 ctx 执行任务，返回停在模型调用上的 run 和任务的结束信号。
func replying(t *testing.T, ctx context.Context) (w *Worker, runID string, done chan error) {
	t.Helper()
	w, m := queued(t)
	calling := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, req *http.Request) {
		// 读完请求体后，服务端才能发现客户端断开。
		_, _ = io.Copy(io.Discard, req.Body)
		close(calling)
		<-req.Context().Done()
	}))
	t.Cleanup(server.Close)
	addDefaultModel(t, w, server.URL)
	done = make(chan error, 1)
	go func() { done <- w.Work(ctx, job(m.ConversationID)) }()
	select {
	case <-calling:
	case <-time.After(10 * time.Second):
		t.Fatal("the model was not called")
	}
	return w, lastRun(t, w, m.ConversationID), done
}

func TestServiceStopAsksToResend(t *testing.T) {
	ctx, stopService := context.WithCancel(t.Context())
	defer stopService()
	w, id, done := replying(t, ctx)
	stopService()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	assertState(t, w, id, chat.RunFailed, 1)
	if msg := notice(t, w.Pool, id); msg != errInterrupted.msg {
		t.Fatalf("message=%q", msg)
	}
}

func TestMemberStopIsNotAFailure(t *testing.T) {
	w, id, done := replying(t, t.Context())
	w.mu.Lock()
	w.running[id](errStopped)
	w.mu.Unlock()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	assertState(t, w, id, chat.RunAborted, 1)
}

// 超过时限的 run 按停止收尾，已经写出的内容保留。
func TestTimeoutEndsTheRun(t *testing.T) {
	t.Parallel()
	ctx, expire := newExpiring(t)
	w, id, done := replying(t, ctx)
	expire()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	assertState(t, w, id, chat.RunAborted, 1)
	if msg := notice(t, w.Pool, id); msg != "已停止" {
		t.Fatalf("message=%q", msg)
	}
}

// 异常退出后，启动时给没处理完的会话各投递一个任务。同一个任务先结束遗留的 run，再处理等待的消息。
func TestRecoverEndsLeftoverRunsAndContinues(t *testing.T) {
	w, r := started(t)
	conv := r.ConversationID
	ask(t, w, conv, r.UserID, "还在吗")
	idle := scalar(t, w.Pool, `insert into conversations(agent_id,kind,user_id) values($1,'web',$2) returning id`, r.AgentID, r.UserID)
	waiting := scalar(t, w.Pool, `insert into conversations(agent_id,kind,user_id) values($1,'web',$2) returning id`, r.AgentID, r.UserID)
	ask(t, w, waiting, r.UserID, "在等")
	if err := w.Recover(t.Context()); err != nil {
		t.Fatal(err)
	}
	queuedFor := func(conv string) string {
		return scalar(t, w.Pool, `select count(*)::text from river_job where kind='user_messages' and args->>'conversationId'=$1`, conv)
	}
	if got := queuedFor(conv) + queuedFor(waiting) + queuedFor(idle); got != "110" {
		t.Fatalf("jobs = %s", got)
	}

	var models requestLog
	addDefaultModel(t, w, models.server(t).URL)
	work(t, w, conv)
	assertState(t, w, r.ID, chat.RunFailed, 1)
	if msg := notice(t, w.Pool, r.ID); msg != errInterrupted.msg {
		t.Fatalf("message=%q", msg)
	}
	if got := outcome(t, w, conv); got != "你好:accepted failed, 还在吗:accepted succeeded" {
		t.Fatal(got)
	}
}

// 原来的任务都丢了，重启时每个会话只投递一个任务，它要把几轮等待的消息全部处理完。
func TestOneJobHandlesEveryWaitingRound(t *testing.T) {
	w, m := queued(t)
	var models requestLog
	addDefaultModel(t, w, models.server(t).URL)
	group := scalar(t, w.Pool, `insert into conversations(agent_id,kind) select agent_id,'feishu_group' from conversations where id=$1 returning id`, m.ConversationID)
	other := scalar(t, w.Pool, `insert into users(name) values('乙') returning id`)
	ask(t, w, group, m.UserID, "甲问")
	ask(t, w, group, other, "乙问")

	rounds := 1
	for ; rounds < 10; rounds++ {
		err := w.Work(t.Context(), job(group))
		if err == nil {
			break
		}
		if !snoozed(err) {
			t.Fatal(err)
		}
	}
	if got := outcome(t, w, group); rounds != 2 || got != "甲问:accepted succeeded, 乙问:accepted succeeded" {
		t.Fatalf("after %d rounds: %s", rounds, got)
	}
}

func TestStoppingKeepsNewMessagesWaiting(t *testing.T) {
	w, r := started(t)
	conv := r.ConversationID
	ask(t, w, conv, r.UserID, "再问一句")
	w.Stopping()
	if got := w.acceptMore(t.Context(), r); len(got) != 0 {
		t.Fatalf("accepted %d messages while stopping", len(got))
	}
	// 这时才轮到的任务也不开始新的 run，留到重启以后。
	if _, err := w.q.FinishRun(t.Context(), query.FinishRunParams{ID: r.ID, Status: string(chat.RunSucceeded)}); err != nil {
		t.Fatal(err)
	}
	if err := w.Work(t.Context(), job(conv)); !snoozed(err) {
		t.Fatalf("the job is gone: %v", err)
	}
	if got := outcome(t, w, conv); got != "你好:accepted succeeded, 再问一句:pending" {
		t.Fatal(got)
	}
	if got := w.Timeout(nil); got != queue.RunTimeout {
		t.Fatal(got)
	}
}
