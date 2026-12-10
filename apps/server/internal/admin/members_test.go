package admin

import (
	"context"
	"os"
	"testing"

	"orvia/internal/platform/db"
)

// TestKeepsAnAdminWithAPassword 依赖空测试库，需通过环境变量 ORVIA_TEST_DATABASE_URL 指定连接串。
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
	s := New(pool, nil, nil)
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

	// 从未设置过密码管理员的租户（如通过 dev-session 初始化）仍可正常管理成员状态。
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
	var agent string
	if err := pool.QueryRow(ctx, `insert into agents (tenant_id, name, system_prompt, persona) values ($1, 'a', 'p', '{}') returning id`, other).Scan(&agent); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `insert into scheduled_tasks (tenant_id, user_id, agent_id, name, prompt, cron, target) values ($1, $2, $3, 'n', 'p', '0 9 * * *', '{}')`,
		other, someone, agent); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `insert into web_sessions (tenant_id, user_id, token_hash, expires_at) values ($1, $2, 'h-' || gen_random_uuid(), now() + interval '1 day')`,
		other, someone); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateMember(ctx, other, admin, someone, nil, &disabled); err != nil {
		t.Fatal("no password admins to protect, so this must go through:", err)
	}
	var sessions, tasks int
	if err := pool.QueryRow(ctx, `select (select count(*) from web_sessions where user_id = $1), (select count(*) from scheduled_tasks where user_id = $1 and enabled)`,
		someone).Scan(&sessions, &tasks); err != nil {
		t.Fatal(err)
	}
	if sessions != 0 || tasks != 0 {
		t.Fatalf("after disabling: %d sessions, %d enabled tasks", sessions, tasks)
	}
}
