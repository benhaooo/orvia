package setup

import (
	"context"
	"errors"
	"testing"
	"time"

	"orvia/internal/platform/crypto"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/dbtest"
)

func TestPrepareRefusesAnotherKey(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := t.Context()
	for range 2 {
		if err := Prepare(ctx, pool, crypto.New("first")); err != nil {
			t.Fatal(err)
		}
	}
	if err := Prepare(ctx, pool, crypto.New("second")); !errors.Is(err, ErrWrongKey) {
		t.Fatalf("another key: %v", err)
	}
	if err := Prepare(ctx, pool, crypto.New("first")); err != nil {
		t.Fatalf("the original key stopped working: %v", err)
	}
}

func TestFreshInstall(t *testing.T) {
	pool := dbtest.Pool(t)
	for range 2 {
		if err := Prepare(t.Context(), pool, crypto.New("k")); err != nil {
			t.Fatal(err)
		}
	}
	for table, want := range map[string]int{
		"deployment": 1, "agents": 1, "sandbox_settings": 1, "model_services": 0, "models": 0, "feishu_app": 0, "oidc_provider": 0,
	} {
		var n int
		if err := pool.QueryRow(t.Context(), "select count(*) from "+table).Scan(&n); err != nil || n != want {
			t.Errorf("%s: %d rows, want %d (%v)", table, n, want, err)
		}
	}
	// 还没有接入飞书，所以没有飞书工具。
	var tools string
	if err := pool.QueryRow(t.Context(), "select string_agg(tool, ' ' order by tool) from agent_tools").Scan(&tools); err != nil || tools != "create_scheduled_task current_time list_scheduled_tasks manage_scheduled_task" {
		t.Errorf("the first agent has %s (%v)", tools, err)
	}
}

func TestPrepareRefusesNewerSchema(t *testing.T) {
	for _, table := range []string{
		"insert into goose_db_version (version_id, is_applied) values (99999, true)",
		"insert into river_migration (line, version) values ('main', 9999)",
	} {
		pool := dbtest.Pool(t)
		if _, err := pool.Exec(t.Context(), table); err != nil {
			t.Fatal(err)
		}
		if err := Prepare(t.Context(), pool, crypto.New("k")); !errors.Is(err, db.ErrNewerSchema) {
			t.Fatalf("%s: %v", table, err)
		}
	}
}

func TestWaitChecksWhatPrepareLeft(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := t.Context()
	if err := Prepare(ctx, pool, crypto.New("k")); err != nil {
		t.Fatal(err)
	}
	if err := Wait(ctx, pool, crypto.New("k")); err != nil {
		t.Fatal(err)
	}
	if err := Wait(ctx, pool, crypto.New("another")); !errors.Is(err, ErrWrongKey) {
		t.Fatalf("another key: %v", err)
	}
	if _, err := pool.Exec(ctx, "insert into goose_db_version (version_id, is_applied) values (99999, true)"); err != nil {
		t.Fatal(err)
	}
	if err := Wait(ctx, pool, crypto.New("k")); !errors.Is(err, db.ErrNewerSchema) {
		t.Fatalf("newer schema: %v", err)
	}
}

func TestWaitStopsWithTheService(t *testing.T) {
	pool := dbtest.Pool(t)
	if _, err := pool.Exec(t.Context(), "delete from goose_db_version where version_id = 1"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	if err := Wait(ctx, pool, crypto.New("k")); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("an unprepared database: %v", err)
	}
}
