package runs

import (
	"context"
	"errors"
	"os"
	"testing"

	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
)

// 以下测试需要一个空库：设置 ORVIA_TEST_DATABASE_URL。
func testPool(t *testing.T) *db.Pool {
	t.Helper()
	url := os.Getenv("ORVIA_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set ORVIA_TEST_DATABASE_URL to an empty database")
	}
	ctx := context.Background()
	pool, err := db.Open(ctx, url, 5)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	return pool
}

func scalar(t *testing.T, pool *db.Pool, sql string, args ...any) string {
	t.Helper()
	var v string
	if err := pool.QueryRow(context.Background(), sql, args...).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestStoppedRunDoesNotStart(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	q := query.New(pool)
	tenant := scalar(t, pool, `insert into tenants (slug, name) values ('runs-' || gen_random_uuid(), 't') returning id`)
	agent := scalar(t, pool, `insert into agents (tenant_id, name, system_prompt, persona) values ($1, 'a', 'p', '{}') returning id`, tenant)
	conv := scalar(t, pool, `insert into conversations (tenant_id, agent_id, kind) values ($1, $2, 'web') returning id`, tenant, agent)
	run, err := q.InsertRun(ctx, query.InsertRunParams{TenantID: tenant, ConversationID: conv, AgentID: agent, Prompt: "hi", Source: []byte(`{"type":"web"}`)})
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
	if err := q.FailRun(ctx, query.FailRunParams{ID: run, Error: &msg}); err != nil {
		t.Fatal(err)
	}
	if err := q.FinishRun(ctx, query.FinishRunParams{ID: run, Status: "succeeded"}); err != nil {
		t.Fatal(err)
	}
	if got := scalar(t, pool, `select status from runs where id = $1`, run); got != "aborted" {
		t.Fatalf("status of a stopped run changed to %s", got)
	}
}

func TestDisabledMemberCannotMessageTheBot(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	tenant := scalar(t, pool, `insert into tenants (slug, name) values ('runs-' || gen_random_uuid(), 't') returning id`)
	user := scalar(t, pool, `insert into users (tenant_id, name, role, status) values ($1, '甲', 'member', 'disabled') returning id`, tenant)
	openID := scalar(t, pool, `select 'ou_' || gen_random_uuid()`)
	scalar(t, pool, `insert into external_identities (tenant_id, user_id, provider, app_id, external_id) values ($1, $2, 'feishu', 'cli_test', $3) returning id`,
		tenant, user, openID)

	e := &Enqueuer{pool: pool, q: query.New(pool)}
	if _, err := e.feishuUser(ctx, tenant, "cli_test", openID, ""); !errors.Is(err, errDisabled) {
		t.Fatalf("disabled member: %v", err)
	}
	if active, err := e.q.UserActive(ctx, user); err != nil || active {
		t.Fatalf("UserActive: %v %v", active, err)
	}

	if _, err := pool.Exec(ctx, `update users set status = 'active' where id = $1`, user); err != nil {
		t.Fatal(err)
	}
	if id, err := e.feishuUser(ctx, tenant, "cli_test", openID, ""); err != nil || id != user {
		t.Fatalf("active member: %s %v", id, err)
	}
}
