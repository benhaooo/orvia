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
	var tenant, agent, conv string
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(pool.QueryRow(ctx, "insert into tenants(slug,name) values('test','t') returning id").Scan(&tenant))
	must(pool.QueryRow(ctx, "insert into agents(tenant_id,name,system_prompt,persona) values($1,'a','','{}') returning id", tenant).Scan(&agent))
	must(pool.QueryRow(ctx, "insert into conversations(tenant_id,agent_id,kind) values($1,$2,'web') returning id", tenant, agent).Scan(&conv))
	_, err := pool.Exec(ctx, `insert into live_events(tenant_id,conversation_id,type,data,created_at)
 values ($1,$2,'text','{}',now()-interval '61 minutes'),($1,$2,'run_end','{}',now()-interval '59 minutes')`, tenant, conv)
	must(err)
	wrong, err := q.DeleteExpiredLiveEvents(ctx, "00000000-0000-0000-0000-000000000001")
	must(err)
	if wrong != 0 {
		t.Fatal("cross-tenant deletion")
	}
	worker := CleanupWorker{Queries: q}
	must(worker.Work(ctx, nil))
	events, err := After(ctx, q, tenant, conv, 0)
	must(err)
	if len(events) != 1 || events[0].Type != "run_end" {
		t.Fatal(events)
	}
}
