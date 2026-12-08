package admin

import (
	"context"
	"os"
	"testing"

	"orvia/internal/agent"
	"orvia/internal/platform/db"
)

// TestKeepsAnAdminWithAPassword needs an empty database: ORVIA_TEST_DATABASE_URL.
func TestKeepsAnAdminWithAPassword(t *testing.T) {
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
	var tenant string
	if err := pool.QueryRow(ctx, `insert into tenants (slug, name) values ('admins-' || gen_random_uuid(), 't') returning id`).Scan(&tenant); err != nil {
		t.Fatal(err)
	}
	s := New(pool, nil, agent.ModelConfig{})
	a, err := s.CreateAccount(ctx, tenant, AccountInput{Name: "甲", Email: "a@example.com", Password: "password-a", Role: "admin"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.CreateAccount(ctx, tenant, AccountInput{Name: "乙", Email: "b@example.com", Password: "password-b", Role: "admin"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateAccount(ctx, tenant, AccountInput{Name: "丙", Email: "B@example.com", Password: "password-c", Role: "member"}); err == nil {
		t.Fatal("duplicate email accepted")
	}

	if err := s.RemovePassword(ctx, tenant, b); err != nil {
		t.Fatal(err)
	}
	if err := s.RemovePassword(ctx, tenant, a); err == nil {
		t.Fatal("removed the last admin password")
	}
	member := "member"
	if err := s.UpdateMember(ctx, tenant, b, a, &member, nil); err == nil {
		t.Fatal("demoted the last admin with a password")
	}
	disabled := "disabled"
	if err := s.UpdateMember(ctx, tenant, b, a, nil, &disabled); err == nil {
		t.Fatal("disabled the last admin with a password")
	}
	if _, err := s.SetAccount(ctx, tenant, b, "b@example.com", "password-b2"); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateMember(ctx, tenant, b, a, &member, nil); err != nil {
		t.Fatal("another admin has a password now:", err)
	}

	// A tenant whose admins never had passwords (dev-session) can still manage members.
	var other, admin, someone string
	if err := pool.QueryRow(ctx, `insert into tenants (slug, name) values ('nopw-' || gen_random_uuid(), 't') returning id`).Scan(&other); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `insert into users (tenant_id, name, role) values ($1, 'a', 'admin') returning id`, other).Scan(&admin); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `insert into users (tenant_id, name, role) values ($1, 'b', 'member') returning id`, other).Scan(&someone); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateMember(ctx, other, admin, someone, nil, &disabled); err != nil {
		t.Fatal("no password admins to protect, so this must go through:", err)
	}
}
