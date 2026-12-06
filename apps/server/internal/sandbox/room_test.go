package sandbox

import (
	"context"
	"os"
	"sync"
	"testing"
	"time"

	"orvia/internal/platform/config"
	"orvia/internal/platform/db"
)

// TestClaimsAreOneStep needs an empty database: ORVIA_TEST_DATABASE_URL.
func TestClaimsAreOneStep(t *testing.T) {
	url := os.Getenv("ORVIA_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set ORVIA_TEST_DATABASE_URL to an empty database")
	}
	ctx := context.Background()
	pool, err := db.Open(ctx, url, 30)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	var tenant, agent string
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(pool.QueryRow(ctx, `insert into tenants (slug, name) values ('room-test-' || gen_random_uuid(), 'room test') returning id`).Scan(&tenant))
	must(pool.QueryRow(ctx, `insert into agents (tenant_id, name, system_prompt) values ($1, 'a', '') returning id`, tenant).Scan(&agent))
	convs := make([]string, 12)
	for i := range convs {
		must(pool.QueryRow(ctx, `insert into conversations (tenant_id, agent_id, kind) values ($1, $2, 'web') returning id`, tenant, agent).Scan(&convs[i]))
	}

	s := New(pool, nil, config.Sandbox{})
	st := Settings{MaxRunning: 3, IdleMinutes: 10}
	m := &machine{Template: "t", Network: NetworkOpen}

	// Ten conversations and two previews ask at once: three get a place.
	var wg sync.WaitGroup
	var mu sync.Mutex
	var won []*seat
	for i := range convs {
		one := &seat{tenantID: tenant, conversationID: convs[i], create: m}
		if i >= 10 {
			one = &seat{tenantID: tenant, ephemeral: time.Minute}
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			ok, err := s.claim(ctx, st, one)
			if err != nil {
				t.Error(err)
			}
			if ok {
				mu.Lock()
				won = append(won, one)
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if len(won) != 3 {
		t.Fatalf("%d places taken, limit 3", len(won))
	}
	taken := map[string]bool{}
	for _, w := range won {
		taken[w.conversationID] = true
	}
	var waiting []string
	for _, c := range convs[:10] {
		if !taken[c] {
			waiting = append(waiting, c)
		}
	}
	if ok, _ := s.claim(ctx, st, &seat{tenantID: tenant, conversationID: waiting[0], create: m}); ok {
		t.Fatal("a fourth place")
	}

	// Giving one back makes room for one more.
	s.giveBack(ctx, won[0], ErrNoCapacity)
	if ok, err := s.claim(ctx, st, &seat{tenantID: tenant, conversationID: waiting[0], create: m}); !ok || err != nil {
		t.Fatalf("no room after a place was given back: %v", err)
	}

	// Places claimed by runs that died stop counting after 3 minutes.
	if _, err := pool.Exec(ctx, `update sandboxes set last_used_at = now() - interval '4 minutes' where tenant_id = $1 and sandbox_id = ''`, tenant); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `delete from sandbox_ephemeral where tenant_id = $1`, tenant); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.claim(ctx, st, &seat{tenantID: tenant, conversationID: waiting[1], create: m}); !ok || err != nil {
		t.Fatalf("stale places still count: %v", err)
	}
}
