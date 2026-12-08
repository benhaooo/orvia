package signin

import (
	"context"
	"os"
	"testing"

	"orvia/internal/platform/crypto"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
)

// testService needs an empty database (the app assumes one tenant): ORVIA_TEST_DATABASE_URL.
func testService(t *testing.T) (*Service, *db.Pool, string) {
	t.Helper()
	url := os.Getenv("ORVIA_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set ORVIA_TEST_DATABASE_URL to an empty database")
	}
	ctx := context.Background()
	pool, err := db.Open(ctx, url, 5)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	var tenant string
	if err := pool.QueryRow(ctx, `select id from tenants order by created_at limit 1`).Scan(&tenant); err != nil {
		if err := pool.QueryRow(ctx, `insert into tenants (slug, name) values ('default', '默认企业') returning id`).Scan(&tenant); err != nil {
			t.Fatal(err)
		}
	}
	return New(pool, crypto.New("test"), nil, "http://orvia.test"), pool, tenant
}

func TestSetupAndPasswordLogin(t *testing.T) {
	s, pool, tenant := testService(t)
	ctx := context.Background()
	m, err := s.Methods(ctx)
	if err != nil || !m.Setup {
		t.Fatalf("fresh database should need setup: %+v %v", m, err)
	}

	in := SetupInput{Code: "wrong", Company: "示例科技", Name: "管理员", Email: "Admin@Example.com", Password: "s3cret-pass"}
	if _, err := s.Setup(ctx, in, "1.1.1.1"); err == nil {
		t.Fatal("wrong setup code accepted")
	}
	in.Code = s.SetupCode()
	acc, err := s.Setup(ctx, in, "1.1.1.1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Setup(ctx, in, "1.1.1.1"); err == nil {
		t.Fatal("second setup accepted")
	}
	if m, _ := s.Methods(ctx); m.Setup || m.Company != "示例科技" || len(m.Providers) != 0 {
		t.Fatalf("after setup: %+v", m)
	}

	if got, err := s.Login(ctx, "admin@example.com", "s3cret-pass", "2.2.2.2"); err != nil || got.UserID != acc.UserID {
		t.Fatalf("login: %+v %v", got, err)
	}
	if _, err := s.Login(ctx, "admin@example.com", "nope-nope", "2.2.2.2"); err == nil {
		t.Fatal("wrong password accepted")
	}

	// Members need the admin's permission; admins never do.
	hash := crypto.HashPassword("member-pass")
	email := "m@example.com"
	if _, err := query.New(pool).CreateAccount(ctx, query.CreateAccountParams{TenantID: tenant, Name: "成员", Role: "member", Email: &email, PasswordHash: &hash}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveSettings(ctx, tenant, SettingsInput{Company: "示例科技", MemberPassword: false}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Login(ctx, "m@example.com", "member-pass", "2.2.2.2"); err == nil {
		t.Fatal("member signed in with password login closed")
	}
	if _, err := s.Login(ctx, "admin@example.com", "s3cret-pass", "2.2.2.2"); err != nil {
		t.Fatal("admin must always be able to sign in:", err)
	}
	if m, _ := s.Methods(ctx); m.Password != "admins" {
		t.Fatalf("methods: %+v", m)
	}

	for range 10 {
		_, _ = s.Login(ctx, "m@example.com", "wrong", "3.3.3.3")
	}
	if _, err := s.Login(ctx, "m@example.com", "member-pass", "3.3.3.3"); err == nil || err.Error() == "邮箱或密码不对" {
		t.Fatalf("expected throttling, got %v", err)
	}
}

func TestOIDCMemberLinking(t *testing.T) {
	s, pool, tenant := testService(t)
	ctx := context.Background()
	q := query.New(pool)
	p, err := q.CreateIdentityProvider(ctx, query.CreateIdentityProviderParams{TenantID: tenant, Name: "使用公司账号登录", Issuer: "https://id.example.com",
		ClientID: "c", Scopes: "openid", Enabled: true, AutoCreate: false, AllowedDomains: []string{}})
	if err != nil {
		t.Fatal(err)
	}
	email := "link@example.com"
	existing, err := q.CreateAccount(ctx, query.CreateAccountParams{TenantID: tenant, Name: "老成员", Role: "member", Email: &email})
	if err != nil {
		t.Fatal(err)
	}

	// An unverified email must not take over the member who owns it.
	if _, err := s.memberFor(ctx, p, &Claims{Subject: "s-1", Email: email, Name: "x"}); err == nil {
		t.Fatal("unverified email linked or created an account")
	}
	acc, err := s.memberFor(ctx, p, &Claims{Subject: "s-1", Email: "LINK@example.com", EmailVerified: true, Name: "新名字"})
	if err != nil || acc.UserID != existing {
		t.Fatalf("verified email should link: %+v %v", acc, err)
	}
	// From now on the subject decides, whatever the email says.
	acc, err = s.memberFor(ctx, p, &Claims{Subject: "s-1", Email: "changed@example.com", EmailVerified: true})
	if err != nil || acc.UserID != existing {
		t.Fatalf("subject should find the member: %+v %v", acc, err)
	}

	if _, err := s.memberFor(ctx, p, &Claims{Subject: "s-2", Email: "new@example.com", EmailVerified: true}); err == nil {
		t.Fatal("created a member with auto-create off")
	}
	p.AutoCreate, p.AllowedDomains = true, []string{"example.com"}
	if _, err := s.memberFor(ctx, p, &Claims{Subject: "s-3", Email: "x@other.com", EmailVerified: true}); err == nil {
		t.Fatal("created a member outside the allowed domains")
	}
	acc, err = s.memberFor(ctx, p, &Claims{Subject: "s-2", Email: "new@example.com", EmailVerified: true, Name: "新人"})
	if err != nil || acc.UserID == existing {
		t.Fatalf("should create a member: %+v %v", acc, err)
	}
	var role string
	if err := pool.QueryRow(ctx, `select role from users where id = $1`, acc.UserID).Scan(&role); err != nil || role != "member" {
		t.Fatalf("new OIDC users are members, got %q %v", role, err)
	}

	if _, err := pool.Exec(ctx, `update users set status = 'disabled' where id = $1`, existing); err != nil {
		t.Fatal(err)
	}
	if _, err := s.memberFor(ctx, p, &Claims{Subject: "s-1"}); err == nil {
		t.Fatal("disabled member signed in")
	}
}

func TestMergeBotMadeMember(t *testing.T) {
	_, pool, tenant := testService(t)
	ctx := context.Background()
	q := query.New(pool)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	email, hash := "merge-to@example.com", crypto.HashPassword("password-x")
	to, err := q.CreateAccount(ctx, query.CreateAccountParams{TenantID: tenant, Name: "网页成员", Role: "member", Email: &email, PasswordHash: &hash})
	must(err)
	var from, agent, conv string
	must(pool.QueryRow(ctx, `insert into users (tenant_id, name, role) values ($1, '飞书来的', 'member') returning id`, tenant).Scan(&from))
	must(pool.QueryRow(ctx, `insert into agents (tenant_id, name, system_prompt, persona) values ($1, 'a', '', '{}') returning id`, tenant).Scan(&agent))
	must(pool.QueryRow(ctx, `insert into conversations (tenant_id, agent_id, kind, user_id) values ($1, $2, 'feishu_p2p', $3) returning id`, tenant, agent, from).Scan(&conv))
	_, err = pool.Exec(ctx, `insert into external_identities (tenant_id, user_id, provider, app_id, external_id) values ($1, $2, 'feishu', 'cli_merge', 'ou_merge')`, tenant, from)
	must(err)
	for _, u := range []string{from, to} {
		_, err = pool.Exec(ctx, `insert into user_tokens (tenant_id, user_id, provider, app_id, access_token, expires_at) values ($1, $2, 'feishu', 'cli_merge', $3, now())`, tenant, u, "token-of-"+u)
		must(err)
	}

	if bot, err := q.IsBotMadeMember(ctx, from); err != nil || !bot {
		t.Fatalf("a member with only a Feishu identity is bot-made: %v %v", bot, err)
	}
	if bot, _ := q.IsBotMadeMember(ctx, to); bot {
		t.Fatal("a member with a password is not bot-made")
	}

	tx, err := pool.Begin(ctx)
	must(err)
	must(MergeMember(ctx, query.New(tx), from, to))
	must(tx.Commit(ctx))

	var owner, identityOwner, token string
	must(pool.QueryRow(ctx, `select user_id from conversations where id = $1`, conv).Scan(&owner))
	must(pool.QueryRow(ctx, `select user_id from external_identities where external_id = 'ou_merge'`).Scan(&identityOwner))
	must(pool.QueryRow(ctx, `select access_token from user_tokens where app_id = 'cli_merge'`).Scan(&token))
	if owner != to || identityOwner != to || token != "token-of-"+to {
		t.Fatalf("after merge: conversation %s, identity %s, token %s", owner, identityOwner, token)
	}
	var left int
	must(pool.QueryRow(ctx, `select count(*) from users where id = $1`, from).Scan(&left))
	if left != 0 {
		t.Fatal("the merged member is still there")
	}
}
