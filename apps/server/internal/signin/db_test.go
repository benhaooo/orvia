package signin

import (
	"context"
	"testing"

	"orvia/internal/platform/crypto"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/dbtest"
	"orvia/internal/platform/db/query"
)

// testService 返回服务，库里已有初始化时写入的企业设置行。
func testService(t *testing.T) (*Service, *db.Pool) {
	t.Helper()
	pool := dbtest.Pool(t)
	if err := query.New(pool).EnsureDeployment(context.Background(), "默认企业"); err != nil {
		t.Fatal(err)
	}
	return New(pool, crypto.New("test"), nil, "http://orvia.test"), pool
}

func TestSetupAndPasswordLogin(t *testing.T) {
	s, pool := testService(t)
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

	// 普通成员受管理员开关限制，但管理员始终允许使用密码登录。
	hash := crypto.HashPassword("member-pass")
	email := "m@example.com"
	if _, err := query.New(pool).CreateAccount(ctx, query.CreateAccountParams{Name: "成员", Role: "member", Email: &email, PasswordHash: &hash}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveSettings(ctx, SettingsInput{Company: "示例科技", MemberPassword: false}); err != nil {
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
	s, pool := testService(t)
	ctx := context.Background()
	q := query.New(pool)
	p, err := q.CreateIdentityProvider(ctx, query.CreateIdentityProviderParams{
		Name: "使用公司账号登录", Issuer: "https://id.example.com",
		ClientID: "c", Scopes: "openid", Enabled: true, AutoCreate: false, AllowedDomains: []string{},
	})
	if err != nil {
		t.Fatal(err)
	}
	email := "link@example.com"
	existing, err := q.CreateAccount(ctx, query.CreateAccountParams{Name: "老成员", Role: "member", Email: &email})
	if err != nil {
		t.Fatal(err)
	}

	// 未经身份源验证的邮箱绝不能自动关联并接管已有成员账号。
	if _, err := s.memberFor(ctx, p, &Claims{Subject: "s-1", Email: email, Name: "x"}); err == nil {
		t.Fatal("unverified email linked or created an account")
	}
	acc, err := s.memberFor(ctx, p, &Claims{Subject: "s-1", Email: "LINK@example.com", EmailVerified: true, Name: "新名字"})
	if err != nil || acc.UserID != existing {
		t.Fatalf("verified email should link: %+v %v", acc, err)
	}
	// 一旦完成绑定，后续均以身份源的 subject 为准，不再受邮箱变更影响。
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
	_, pool := testService(t)
	ctx := context.Background()
	q := query.New(pool)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	email, hash := "merge-to@example.com", crypto.HashPassword("password-x")
	to, err := q.CreateAccount(ctx, query.CreateAccountParams{Name: "网页成员", Role: "member", Email: &email, PasswordHash: &hash})
	must(err)
	var from, agent, conv string
	must(pool.QueryRow(ctx, `insert into users (name, role) values ('飞书来的', 'member') returning id`).Scan(&from))
	must(pool.QueryRow(ctx, `insert into agents (name, system_prompt, persona) values ('a', '', '{}') returning id`).Scan(&agent))
	must(pool.QueryRow(ctx, `insert into conversations (agent_id, kind, user_id) values ($1, 'feishu_p2p', $2) returning id`, agent, from).Scan(&conv))
	_, err = pool.Exec(ctx, `insert into external_identities (user_id, provider, app_id, external_id) values ($1, 'feishu', 'cli_merge', 'ou_merge')`, from)
	must(err)
	for _, u := range []string{from, to} {
		_, err = pool.Exec(ctx, `insert into user_tokens (user_id, provider, app_id, access_token, expires_at) values ($1, 'feishu', 'cli_merge', $2, now())`, u, "token-of-"+u)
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
