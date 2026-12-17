package sandbox

import (
	"context"
	"sync"
	"testing"
	"time"

	"orvia/internal/platform/config"
	"orvia/internal/platform/crypto"
	"orvia/internal/platform/db/dbtest"
	"orvia/internal/platform/db/query"
)

func TestClaimsAreOneStep(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.Pool(t)
	var agent string
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(pool.QueryRow(ctx, `insert into agents (name, system_prompt, persona) values ('a', '', '{}') returning id`).Scan(&agent))
	convs := make([]string, 12)
	for i := range convs {
		must(pool.QueryRow(ctx, `insert into conversations (agent_id, kind) values ($1, 'web') returning id`, agent).Scan(&convs[i]))
	}

	box := crypto.New("test")
	must(ImportEnv(ctx, query.New(pool), box, config.Sandbox{}))
	_, err := pool.Exec(ctx, `update sandbox_settings set max_running = 3, idle_minutes = 10`)
	must(err)
	s := New(pool, box)
	m := &machine{Template: "t", Network: NetworkOpen}

	var wg sync.WaitGroup
	var mu sync.Mutex
	var won []*seat
	for i := range convs {
		one := &seat{conversationID: convs[i], create: m}
		if i >= 10 {
			one = &seat{ephemeral: time.Minute}
		}
		wg.Go(func() {
			ok, err := s.claim(ctx, one)
			if err != nil {
				t.Error(err)
			}
			if ok {
				mu.Lock()
				won = append(won, one)
				mu.Unlock()
			}
		})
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
	if ok, _ := s.claim(ctx, &seat{conversationID: waiting[0], create: m}); ok {
		t.Fatal("a fourth place")
	}

	s.giveBack(ctx, won[0], ErrNoCapacity)
	if ok, err := s.claim(ctx, &seat{conversationID: waiting[0], create: m}); !ok || err != nil {
		t.Fatalf("no room after a place was given back: %v", err)
	}

	if _, err := pool.Exec(ctx, `update sandboxes set last_used_at = now() - interval '4 minutes' where sandbox_id = ''`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `delete from sandbox_ephemeral`); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.claim(ctx, &seat{conversationID: waiting[1], create: m}); !ok || err != nil {
		t.Fatalf("stale places still count: %v", err)
	}
}
