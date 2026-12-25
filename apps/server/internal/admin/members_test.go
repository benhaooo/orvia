package admin

import (
	"context"
	"testing"

	"orvia/internal/platform/db/dbtest"
)

func TestKeepsAnAdminWithAPassword(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.Pool(t)
	s := New(pool, nil, nil)
	a, err := s.CreateAccount(ctx, AccountInput{Name: "甲", Email: "a@example.com", Password: "password-a", Role: "admin"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.CreateAccount(ctx, AccountInput{Name: "乙", Email: "b@example.com", Password: "password-b", Role: "admin"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateAccount(ctx, AccountInput{Name: "丙", Email: "B@example.com", Password: "password-c", Role: "member"}); err == nil {
		t.Fatal("duplicate email accepted")
	}

	if err := s.RemovePassword(ctx, b); err != nil {
		t.Fatal(err)
	}
	if err := s.RemovePassword(ctx, a); err == nil {
		t.Fatal("removed the last admin password")
	}
	member := "member"
	if err := s.UpdateMember(ctx, b, a, &member, nil); err == nil {
		t.Fatal("demoted the last admin with a password")
	}
	disabled := "disabled"
	if err := s.UpdateMember(ctx, b, a, nil, &disabled); err == nil {
		t.Fatal("disabled the last admin with a password")
	}
	if _, err := s.SetAccount(ctx, b, "b@example.com", "password-b2"); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateMember(ctx, b, a, &member, nil); err != nil {
		t.Fatal("another admin has a password now:", err)
	}
}

// 从未设置过密码管理员的部署（如通过 dev-session 初始化）仍可正常管理成员状态；停用成员时删掉会话并停用定时任务。
func TestDisableWithoutPasswordAdmins(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.Pool(t)
	s := New(pool, nil, nil)
	var admin, someone, agent string
	if err := pool.QueryRow(ctx, `insert into users (name, role) values ('a', 'admin') returning id`).Scan(&admin); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `insert into users (name, role) values ('b', 'member') returning id`).Scan(&someone); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `insert into agents (name, system_prompt, persona) values ('a', 'p', '{}') returning id`).Scan(&agent); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `with c as (insert into conversations (agent_id, kind, user_id) values ($2, 'scheduled', $1) returning id)
 insert into scheduled_tasks (user_id, agent_id, name, prompt, cron, deliver_to, conversation_id, next_run_at) select $1, $2, 'n', 'p', '0 9 * * *', 'web', id, now() from c`,
		someone, agent); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `insert into web_sessions (user_id, token_hash, expires_at) values ($1, 'h-' || gen_random_uuid(), now() + interval '1 day')`,
		someone); err != nil {
		t.Fatal(err)
	}
	disabled := "disabled"
	if err := s.UpdateMember(ctx, admin, someone, nil, &disabled); err != nil {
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
