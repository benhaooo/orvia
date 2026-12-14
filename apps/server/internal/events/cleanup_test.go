package events

import (
	"testing"

	"orvia/internal/platform/db/dbtest"
	"orvia/internal/platform/db/query"
)

func TestDeleteExpiredLiveEvents(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := t.Context()
	q := query.New(pool)
	var agent, conv string
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(pool.QueryRow(ctx, "insert into agents(name,system_prompt,persona) values('a','','{}') returning id").Scan(&agent))
	must(pool.QueryRow(ctx, "insert into conversations(agent_id,kind) values($1,'web') returning id", agent).Scan(&conv))
	_, err := pool.Exec(ctx, `insert into live_events(conversation_id,type,data,created_at)
 values ($1,'text','{}',now()-interval '61 minutes'),($1,'run_end','{}',now()-interval '59 minutes')`, conv)
	must(err)
	worker := CleanupWorker{Queries: q}
	must(worker.Work(ctx, nil))
	events, err := After(ctx, q, conv, 0)
	must(err)
	if len(events) != 1 || events[0].Type != "run_end" {
		t.Fatal(events)
	}
}
