package tasks

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"orvia/internal/platform/db"
	"orvia/internal/platform/db/dbtest"
	"orvia/internal/platform/db/query"
)

func TestDisabledOwnersTasksDoNotRun(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.Pool(t)
	scalar := func(sql string, args ...any) string {
		var v string
		if err := pool.QueryRow(ctx, sql, args...).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	agent := scalar(`insert into agents (name, system_prompt, persona) values ('a', 'p', '{}') returning id`)
	user := scalar(`insert into users (name, role, status) values ('甲', 'member', 'disabled') returning id`)
	conv := scalar(`insert into conversations (agent_id, kind, user_id) values ($1, 'scheduled', $2) returning id`, agent, user)
	task := scalar(`insert into scheduled_tasks (user_id, agent_id, name, prompt, cron, target, conversation_id, next_run_at)
		values ($1, $2, 'n', 'p', '0 9 * * *', '{}', $3, now() - interval '1 minute') returning id`, user, agent, conv)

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
