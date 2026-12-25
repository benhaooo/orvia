package runs

import (
	"context"
	"errors"
	"testing"

	"orvia/internal/feishu"
	"orvia/internal/platform/crypto"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/dbtest"
	"orvia/internal/platform/db/query"
	"orvia/internal/platform/notify"
	"orvia/internal/platform/queue"
)

func scalar(t *testing.T, pool *db.Pool, sql string, args ...any) string {
	t.Helper()
	var v string
	if err := pool.QueryRow(context.Background(), sql, args...).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestStoppedRunDoesNotStart(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := context.Background()
	q := query.New(pool)
	agent := scalar(t, pool, `insert into agents (name, system_prompt, persona) values ('a', 'p', '{}') returning id`)
	conv := scalar(t, pool, `insert into conversations (agent_id, kind) values ($1, 'web') returning id`, agent)
	run, err := q.InsertRun(ctx, query.InsertRunParams{ConversationID: conv, AgentID: agent, Prompt: "hi", Source: []byte(`{"type":"web"}`)})
	if err != nil {
		t.Fatal(err)
	}

	if n, err := q.AbortQueuedRun(ctx, run); err != nil || n != 1 {
		t.Fatalf("abort: %d %v", n, err)
	}
	if n, err := q.StartRun(ctx, run); err != nil || n != 0 {
		t.Fatalf("a stopped run started: %d %v", n, err)
	}
	msg := "x"
	if n, err := q.FailRun(ctx, query.FailRunParams{ID: run, Error: &msg}); err != nil || n != 0 {
		t.Fatalf("fail stopped run: rows=%d err=%v", n, err)
	}
	if n, err := q.FinishRun(ctx, query.FinishRunParams{ID: run, Status: string(StatusSucceeded)}); err != nil || n != 0 {
		t.Fatalf("finish stopped run: rows=%d err=%v", n, err)
	}
	if got := scalar(t, pool, `select status from runs where id = $1`, run); Status(got) != StatusAborted {
		t.Fatalf("status of a stopped run changed to %s", got)
	}
}

func TestBotIgnoresMessagesItMustNotAnswer(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := t.Context()
	agent := scalar(t, pool, `insert into agents (name, system_prompt, persona) values ('a', 'p', '{}') returning id`)
	execSQL(t, pool, `insert into feishu_app (app_id, secret, edition, agent_id) values ('cli_test', 's', 'feishu', $1)`, agent)
	user := scalar(t, pool, `insert into users (name, status) values ('甲', 'disabled') returning id`)
	execSQL(t, pool, `insert into feishu_accounts values ($1, 'cli_old', 'ou_old', 'on_1')`, user)
	jobs, err := queue.New(pool, queue.Options{})
	if err != nil {
		t.Fatal(err)
	}
	// 没有加载应用配置，所以机器人回复说明时返回 ErrNotConfigured，测试不连飞书。
	e := NewEnqueuer(pool, jobs, notify.New(pool), feishu.NewService(pool, crypto.New("test")), nil)
	counts := func() string {
		return scalar(t, pool, `select (select count(*) from users) || ' ' || (select count(*) from conversations) || ' ' || (select count(*) from runs)`)
	}
	msg := feishu.Inbound{AppID: "cli_test", ChatID: "oc", ChatType: "p2p", MessageID: "om_1", OpenID: "ou_new", UnionID: "on_1", Text: "你好"}

	if err := e.EnqueueFeishu(ctx, msg); !errors.Is(err, feishu.ErrNotConfigured) || counts() != "1 0 0" {
		t.Fatalf("disabled member: %v, %s", err, counts())
	}
	replaced := msg
	replaced.AppID, replaced.UnionID = "cli_old", "on_stranger"
	if err := e.EnqueueFeishu(ctx, replaced); err != nil || counts() != "1 0 0" {
		t.Fatalf("message from a replaced app: %v, %s", err, counts())
	}
	execSQL(t, pool, `update users set status = 'active'`)
	execSQL(t, pool, `update feishu_app set enabled = false`)
	if err := e.EnqueueFeishu(ctx, msg); err != nil || counts() != "1 0 0" {
		t.Fatalf("message while switched off: %v, %s", err, counts())
	}
	execSQL(t, pool, `update feishu_app set enabled = true`)
	if err := e.EnqueueFeishu(ctx, msg); err != nil || counts() != "1 1 1" {
		t.Fatalf("active member: %v, %s", err, counts())
	}
	if got := scalar(t, pool, `select user_id::text from runs`); got != user {
		t.Fatalf("run belongs to %s, want %s", got, user)
	}
}
