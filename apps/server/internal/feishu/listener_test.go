package feishu

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/larksuite/oapi-sdk-go/v3/event/dispatcher/callback"

	"orvia/internal/confirmations"
	"orvia/internal/platform/db/query"
)

type countDecisions struct{ n int }

func (c *countDecisions) DecideFromFeishu(context.Context, string, string, confirmations.Status) confirmations.FeishuReply {
	c.n++
	return confirmations.FeishuReply{ToastType: "success"}
}

func TestCardOfAReplacedAppIsRefused(t *testing.T) {
	f := newFixture(t)
	decided := &countDecisions{}
	l := &Listener{Feishu: f.s, Pool: f.pool, Confirmations: decided}
	click := &callback.CardActionTriggerEvent{Event: &callback.CardActionTriggerRequest{
		Operator: &callback.Operator{OpenID: "ou_1"},
		Action:   &callback.CallBackAction{Value: map[string]any{"orvia": "confirm", "id": "a1"}},
	}}
	if r := l.onCardAction(t.Context(), "cli_old", click); r.Toast.Type != "success" || decided.n != 1 {
		t.Fatalf("%+v, %d decisions", r.Toast, decided.n)
	}
	f.use("cli_new")
	if r := l.onCardAction(t.Context(), "cli_old", click); r.Toast.Type != "warning" || decided.n != 1 {
		t.Fatalf("%+v, %d decisions", r.Toast, decided.n)
	}
}

func TestLongConnectionFollowsTheApp(t *testing.T) {
	f := newFixture(t)
	fakeFeishu(t, func(*http.Request) (int, any) { return http.StatusServiceUnavailable, map[string]any{} })
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	l := &Listener{Feishu: f.s, Pool: f.pool}
	socketOf := func() *socket {
		l.mu.Lock()
		defer l.mu.Unlock()
		return l.socket
	}
	status := func() string {
		return f.scalar(`select app_id || ' ' || (state = 'idle')::text || ' ' || (last_event_at is not null)::text from feishu_connection`)
	}

	l.sync(ctx)
	first := socketOf()
	if first == nil || first.app.AppID != "cli_old" {
		t.Fatalf("socket=%+v", first)
	}
	l.mark(ctx, "cli_old")
	l.report(ctx)
	if got := status(); got != "cli_old false true" {
		t.Fatalf("status: %s", got)
	}
	// 只改智能体等配置时不重连。
	f.reload()
	l.sync(ctx)
	if socketOf() != first {
		t.Fatal("reconnected without a change")
	}

	f.use("cli_new")
	l.sync(ctx)
	second := socketOf()
	if second == nil || second.app.AppID != "cli_new" {
		t.Fatalf("socket=%+v", second)
	}
	// 旧应用晚到的事件和状态都不算在新应用上。
	l.mark(ctx, "cli_new")
	l.write(ctx, "cli_old", "idle", "")
	if got := status(); got != "cli_new false true" {
		t.Fatalf("status: %s", got)
	}
	if conn, last, err := ReadStatus(ctx, query.New(f.pool), "cli_old"); conn != nil || last != nil || err != nil {
		t.Fatalf("the replaced app still has a status: %+v %v %v", conn, last, err)
	}

	f.exec(`update feishu_app set enabled = false`)
	f.reload()
	l.sync(ctx)
	if socketOf() != nil || status() != "cli_new true true" {
		t.Fatalf("still connected after being switched off: %s", status())
	}
}

func TestStoppingWaitsForReceivedMessages(t *testing.T) {
	f := newFixture(t)
	f.exec(`update feishu_app set enabled = false`)
	f.reload()
	l := &Listener{Feishu: f.s, Pool: f.pool}
	written := make(chan struct{})
	l.handling.Go(func() { <-written })
	ctx, stop := context.WithCancel(t.Context())
	stopped := make(chan struct{})
	go func() { l.Run(ctx); close(stopped) }()
	stop()
	select {
	case <-stopped:
		t.Fatal("stopped before the message was written")
	case <-time.After(100 * time.Millisecond):
	}
	close(written)
	<-stopped
}
