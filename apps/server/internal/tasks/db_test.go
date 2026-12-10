package tasks

import (
	"context"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"

	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
)

// 需要一个空库：设置 ORVIA_TEST_DATABASE_URL。
func TestDisabledOwnersTasksDoNotRun(t *testing.T) {
	url := os.Getenv("ORVIA_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set ORVIA_TEST_DATABASE_URL to an empty database")
	}
	ctx := context.Background()
	pool, err := db.Open(ctx, url, 5)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	scalar := func(sql string, args ...any) string {
		var v string
		if err := pool.QueryRow(ctx, sql, args...).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	tenant := scalar(`insert into tenants (slug, name) values ('tasks-' || gen_random_uuid(), 't') returning id`)
	agent := scalar(`insert into agents (tenant_id, name, system_prompt, persona) values ($1, 'a', 'p', '{}') returning id`, tenant)
	user := scalar(`insert into users (tenant_id, name, role, status) values ($1, '甲', 'member', 'disabled') returning id`, tenant)
	task := scalar(`insert into scheduled_tasks (tenant_id, user_id, agent_id, name, prompt, cron, target, next_run_at)
		values ($1, $2, $3, 'n', 'p', '0 9 * * *', '{}', now() - interval '1 minute') returning id`, tenant, user, agent)

	due := func() (string, error) {
		var id string
		err := db.Tx(ctx, pool, func(tx pgx.Tx) error {
			row, err := query.New(tx).NextDueTask(ctx)
			id = row.ID
			return err
		})
		return id, err
	}
	if id, err := due(); !db.NoRows(err) {
		t.Fatalf("a disabled owner's task is due: %s %v", id, err)
	}
	if _, err := pool.Exec(ctx, `update users set status = 'active' where id = $1`, user); err != nil {
		t.Fatal(err)
	}
	if id, err := due(); err != nil || id != task {
		t.Fatalf("an active owner's task: %s %v", id, err)
	}
}
