package confirmations

import (
	"context"
	"strings"
	"testing"
	"time"

	"orvia/internal/platform/db"
	"orvia/internal/platform/db/dbtest"
	"orvia/internal/platform/notify"
)

type fixture struct {
	*testing.T
	pool      *db.Pool
	s         *Service
	me, runID string
	// 员工看到过的内容，每次变化一行。
	shown     []string
	lastShown Card
	// 第一次看到卡片时做什么。
	onShow func(Card)
}

func newFixture(t *testing.T) *fixture {
	f := &fixture{T: t, pool: dbtest.Pool(t)}
	hub := notify.New(f.pool)
	go hub.Run(t.Context())
	f.s = New(f.pool, hub)
	agent := f.scalar(`insert into agents (name, system_prompt, persona) values ('a', '', '{}') returning id`)
	f.me = f.scalar(`insert into users (name) values ('甲') returning id`)
	conv := f.scalar(`insert into conversations (agent_id, kind, user_id) values ($1, 'web', $2) returning id`, agent, f.me)
	f.runID = f.scalar(`insert into runs (conversation_id, agent_id, user_id, status) values ($1, $2, $3, 'running') returning id`, conv, agent, f.me)
	f.scalar(`insert into feishu_app (app_id, secret, edition, agent_id) values ('cli', 's', 'feishu', $1) returning app_id`, agent)
	f.scalar(`insert into feishu_accounts (user_id, app_id, open_id) values ($1, 'cli', 'ou_me') returning open_id`, f.me)
	return f
}

func (f *fixture) scalar(sql string, args ...any) string {
	f.Helper()
	var v string
	if err := f.pool.QueryRow(context.WithoutCancel(f.Context()), sql, args...).Scan(&v); err != nil {
		f.Fatalf("%s: %v", sql, err)
	}
	return v
}

// ShowCard 记下员工看到的内容。
func (f *fixture) ShowCard(_ context.Context, c Card) error {
	line := []string{string(c.Status)}
	for _, it := range c.Items {
		line = append(line, it.Title+string(it.Status)+it.Detail)
	}
	f.shown, f.lastShown = append(f.shown, strings.Join(line, " ")), c
	if c.Status == StatusPending {
		f.onShow(c)
	}
	return nil
}

func (f *fixture) ask(ctx context.Context) *Asked {
	f.Helper()
	a, err := f.s.Ask(ctx, Request{RunID: f.runID, AfterCallID: "b", Items: []Item{{CallID: "a", Title: "甲"}, {CallID: "b", Title: "乙"}}, Present: f})
	if err != nil {
		f.Fatal(err)
	}
	return a
}

func (f *fixture) stored() string {
	f.Helper()
	return f.scalar(`select status || ' ' || (select string_agg(concat(i->>'callId', i->>'status', i->>'detail'), ' ' order by n) from jsonb_array_elements(items) with ordinality x(i, n)) || ' ' || (decided_at is not null)::text
 from confirmations order by created_at desc limit 1`)
}

func TestApproveAndReportEachResult(t *testing.T) {
	f := newFixture(t)
	other := f.scalar(`insert into users (name) values ('乙') returning id`)
	f.onShow = func(c Card) {
		for _, d := range []struct {
			who  string
			want bool
		}{{other, false}, {f.me, true}, {f.me, false}} {
			if ok, err := f.s.DecideFromWeb(t.Context(), d.who, c.ID, StatusConfirmed); err != nil || ok != d.want {
				t.Errorf("decided %v, %v, want %v", ok, err, d.want)
			}
		}
		if ok, err := f.s.DecideFromWeb(t.Context(), f.me, f.runID, StatusConfirmed); err != nil || ok {
			t.Errorf("decided on a card that does not exist: %v %v", ok, err)
		}
	}
	a := f.ask(t.Context())
	if a.Status() != StatusConfirmed {
		t.Fatal(a.Status())
	}
	first := f.lastShown
	a.Report(t.Context(), 0, true, "好了")
	if got := f.stored(); got != "confirmed adone好了 b true" {
		t.Fatal(got)
	}
	a.Report(t.Context(), 1, false, "没库存")
	if got := f.stored(); got != "failed adone好了 bfailed没库存 true" {
		t.Fatal(got)
	}
	if got := strings.Join(f.shown, " | "); got != "pending 甲 乙 | confirmed 甲 乙 | confirmed 甲done好了 乙 | failed 甲done好了 乙failed没库存" {
		t.Fatal(got)
	}
	// 已经展示的内容可能还在排队写出，不能跟着变。
	if first.Items[0].Status != "" {
		t.Fatalf("a shown card changed: %+v", first)
	}

	a = f.ask(t.Context())
	a.Report(t.Context(), 0, true, "")
	a.Report(t.Context(), 1, true, "")
	if got := f.stored(); got != "done adone bdone true" {
		t.Fatal(got)
	}
}

func TestStoppingCancelsTheCard(t *testing.T) {
	f := newFixture(t)
	ctx, stop := context.WithCancel(t.Context())
	f.onShow = func(Card) { time.AfterFunc(50*time.Millisecond, stop) }
	if a := f.ask(ctx); a.Status() != StatusCancelled || f.stored() != "cancelled a b true" || f.shown[1] != "cancelled 甲 乙" {
		t.Fatalf("%s, %s, %q", a.Status(), f.stored(), f.shown)
	}
	// 停止和同意同时发生时，以先写进去的为准。
	ctx, stop = context.WithCancel(t.Context())
	f.onShow = func(c Card) {
		if ok, err := f.s.DecideFromWeb(t.Context(), f.me, c.ID, StatusConfirmed); err != nil || !ok {
			t.Error(ok, err)
		}
		stop()
	}
	if a := f.ask(ctx); a.Status() != StatusConfirmed {
		t.Fatal(a.Status())
	}
}

func TestDecideFromFeishu(t *testing.T) {
	f := newFixture(t)
	f.onShow = func(c Card) {
		refused := func(who, want string) {
			if r := f.s.DecideFromFeishu(t.Context(), c.ID, who, StatusConfirmed); r.ToastType != "warning" || !strings.Contains(r.ToastContent, want) || r.Card != nil {
				t.Errorf("%s: %+v", who, r)
			}
		}
		refused("ou_other", "只有发起请求的人")
		f.scalar(`update users set status = 'disabled' returning name`)
		refused("ou_me", "已停用")
		f.scalar(`update users set status = 'active' returning name`)
		if r := f.s.DecideFromFeishu(t.Context(), c.ID, "ou_me", StatusCancelled); r.ToastContent != "已取消" || r.Card.Status != StatusCancelled || len(r.Card.Items) != 2 {
			t.Errorf("%+v", r)
		}
		// 再点一次时告诉他已经处理过，并把卡片换成现在的样子。
		if r := f.s.DecideFromFeishu(t.Context(), c.ID, "ou_me", StatusConfirmed); r.ToastContent != "这个操作已经处理过了" || r.Card.Status != StatusCancelled {
			t.Errorf("%+v", r)
		}
	}
	if a := f.ask(t.Context()); a.Status() != StatusCancelled {
		t.Fatal(a.Status())
	}
}
