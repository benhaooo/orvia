package runs

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/riverqueue/river"

	"orvia/internal/platform/queue"
)

// 停在模型调用上的 run：返回它的取消函数和结束信号。
func runningRun(t *testing.T) (w *Worker, r *run, stopService context.CancelFunc, done chan error) {
	t.Helper()
	w, r = queuedRun(t)
	calling := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, req *http.Request) {
		// 读完请求体后，服务端才能发现客户端断开。
		_, _ = io.Copy(io.Discard, req.Body)
		close(calling)
		<-req.Context().Done()
	}))
	t.Cleanup(server.Close)
	addDefaultModel(t, w, server.URL)
	ctx, stopService := context.WithCancel(t.Context())
	t.Cleanup(stopService)
	done = make(chan error, 1)
	go func() { done <- w.Work(ctx, &river.Job[queue.RunArgs]{Args: queue.RunArgs{RunID: r.ID}}) }()
	select {
	case <-calling:
	case <-time.After(10 * time.Second):
		t.Fatal("the model was not called")
	}
	return w, r, stopService, done
}

func TestServiceStopAsksToResend(t *testing.T) {
	w, r, stopService, done := runningRun(t)
	stopService()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	assertState(t, w, r, StatusFailed, 1)
	if msg := scalar(t, w.Pool, `select data->>'error' from live_events where run_id=$1 and type='run_end'`, r.ID); msg != errInterrupted.msg {
		t.Fatalf("message=%q", msg)
	}
}

func TestMemberStopIsNotAFailure(t *testing.T) {
	w, r, _, done := runningRun(t)
	w.mu.Lock()
	w.running[r.ID](errStopped)
	w.mu.Unlock()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	assertState(t, w, r, StatusAborted, 1)
}

func TestRecoverEndsLeftoverRuns(t *testing.T) {
	w, r := queuedRun(t)
	if ok, err := w.start(t.Context(), r); err != nil || !ok {
		t.Fatalf("start: %v %v", ok, err)
	}
	if err := w.Recover(t.Context()); err != nil {
		t.Fatal(err)
	}
	args := jobArgs[queue.RunArgs](t, w.Pool, "run")
	if args.RunID != r.ID {
		t.Fatalf("recovered %q, want %s", args.RunID, r.ID)
	}
	if err := w.Work(t.Context(), &river.Job[queue.RunArgs]{Args: args}); err != nil {
		t.Fatal(err)
	}
	assertState(t, w, r, StatusFailed, 1)
}

func TestStoppingKeepsNewMessagesQueued(t *testing.T) {
	w, r := queuedRun(t)
	user := scalar(t, w.Pool, `insert into users(name) values('甲') returning id`)
	r.UserID = &user
	next := scalar(t, w.Pool, `insert into runs(conversation_id,agent_id,user_id,prompt,source) values($1,$2,$3,'再问一句','{"type":"web"}') returning id`, r.ConversationID, r.AgentID, user)
	w.Stopping()
	if got := w.merge(t.Context(), r, 0); len(got) != 0 {
		t.Fatalf("merged %d messages while stopping", len(got))
	}
	if got := scalar(t, w.Pool, `select status from runs where id=$1`, next); Status(got) != StatusQueued {
		t.Fatalf("status=%s", got)
	}
}
