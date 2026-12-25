package signin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"orvia/internal/auth"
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
	if err := s.SaveSettings(ctx, SettingsInput{Company: "示例科技", MemberPassword: false, AutoJoin: true}); err != nil {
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
	p, err := q.SaveOIDCProvider(ctx, query.SaveOIDCProviderParams{
		Name: "使用公司账号登录", Issuer: "https://id.example.com",
		ClientID: "c", Scopes: "openid", Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	setPolicy := func(autoJoin bool, domains ...string) {
		t.Helper()
		if err := s.SaveSettings(ctx, SettingsInput{
			Company: "默认企业", MemberPassword: true, AutoJoin: autoJoin, AllowedDomains: domains,
		}); err != nil {
			t.Fatal(err)
		}
	}
	email := "link@example.com"
	existing, err := q.CreateAccount(ctx, query.CreateAccountParams{Name: "老成员", Role: "member", Email: &email})
	if err != nil {
		t.Fatal(err)
	}
	otherEmail := "old@other.com"
	otherExisting, err := q.CreateAccount(ctx, query.CreateAccountParams{Name: "外域老成员", Role: "member", Email: &otherEmail})
	if err != nil {
		t.Fatal(err)
	}

	setPolicy(false)
	// 未经身份源验证的邮箱绝不能自动关联并接管已有成员账号。
	if _, err := s.memberFor(ctx, p, &Claims{Subject: "s-1", Email: email, Name: "x"}); err == nil {
		t.Fatal("unverified email linked or created an account")
	}
	acc, err := s.memberFor(ctx, p, &Claims{Subject: "s-1", Email: "LINK@example.com", EmailVerified: true, Name: "新名字"})
	if err != nil || acc.UserID != existing {
		t.Fatalf("verified email should link: %+v %v", acc, err)
	}
	// 一旦完成关联，后续均以身份源的 subject 为准，不受邮箱变更和 auto_join 关闭影响。
	acc, err = s.memberFor(ctx, p, &Claims{Subject: "s-1", Email: "changed@example.com", EmailVerified: true})
	if err != nil || acc.UserID != existing {
		t.Fatalf("subject should find the member: %+v %v", acc, err)
	}
	if _, err := s.memberFor(ctx, p, &Claims{Subject: "s-2", Email: "new@example.com", EmailVerified: true}); err == nil {
		t.Fatal("created a member with auto_join off")
	}

	// 没设域名限制时，未验证邮箱照常忽略，不拦人，也不用它匹配已有成员。
	setPolicy(true)
	acc, err = s.memberFor(ctx, p, &Claims{Subject: "s-unv-open", Email: otherEmail, EmailVerified: false, Name: "未验证新人"})
	if err != nil || acc.UserID == otherExisting {
		t.Fatalf("open policy with unverified email: %+v %v", acc, err)
	}
	var storedEmail *string
	if err := pool.QueryRow(ctx, `select email from users where id = $1`, acc.UserID).Scan(&storedEmail); err != nil || storedEmail != nil {
		t.Fatalf("unverified email must not be saved: %v %v", storedEmail, err)
	}

	// 设了域名限制：域名匹配才建号，未验证邮箱给专门提示，已有成员不受域名限制影响。
	setPolicy(true, "example.com")
	if _, err := s.memberFor(ctx, p, &Claims{Subject: "s-3", Email: "x@other.com", EmailVerified: true}); err == nil || !strings.Contains(err.Error(), "指定邮箱域名") {
		t.Fatalf("domain mismatch: %v", err)
	}
	if _, err := s.memberFor(ctx, p, &Claims{Subject: "s-4", Email: "unv@example.com", EmailVerified: false}); err == nil || !strings.Contains(err.Error(), "还没验证") {
		t.Fatalf("unverified email with domain restriction: %v", err)
	}
	if _, err := s.memberFor(ctx, p, &Claims{Subject: "s-5"}); err == nil || !strings.Contains(err.Error(), "指定邮箱域名") {
		t.Fatalf("missing email with domain restriction: %v", err)
	}
	// 已有成员（即使邮箱不在允许域名内）仍可正常登录。
	acc, err = s.memberFor(ctx, p, &Claims{Subject: "s-old-other", Email: otherEmail, EmailVerified: true})
	if err != nil || acc.UserID != otherExisting {
		t.Fatalf("existing member outside allowed domains: %+v %v", acc, err)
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
	for name, c := range map[string]*Claims{
		"subject": {Subject: "s-1"},
		"email":   {Subject: "s-9", Email: email, EmailVerified: true},
	} {
		if _, err := s.memberFor(ctx, p, c); err == nil {
			t.Fatalf("disabled member signed in by %s", name)
		}
	}
}

// 登录走完整流程：从登录页拿到地址，经身份源回来。
func TestNewIssuerDropsOldSubjects(t *testing.T) {
	s, pool := testService(t)
	ctx := t.Context()
	s.sessions = auth.New(pool, s.publicURL)
	if _, err := query.New(pool).CreateAccount(ctx, query.CreateAccountParams{Name: "管理员", Role: "admin"}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	(&Handlers{SignIn: s, Sessions: s.sessions}).Register(mux)
	// get 返回跳转地址和写下的第一个 Cookie。
	get := func(path string, cookies ...*http.Cookie) (*url.URL, *http.Cookie) {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, path, http.NoBody)
		for _, c := range cookies {
			r.AddCookie(c)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		to, err := url.Parse(w.Header().Get("Location"))
		if err != nil || w.Code != http.StatusFound {
			t.Fatalf("%s: %d %s %v", path, w.Code, w.Body, err)
		}
		set, err := http.ParseSetCookie(w.Header().Get("Set-Cookie"))
		if err != nil {
			t.Fatal(err)
		}
		return to, set
	}
	// login 用 idp 里 sub 为 u-42 的账号登录，返回登录后的跳转地址。
	login := func(idp *fakeIdP, extra map[string]any) string {
		t.Helper()
		m, err := s.Methods(ctx)
		if err != nil || len(m.Providers) != 1 || m.Providers[0].Type != "oidc" {
			t.Fatalf("methods: %+v %v", m, err)
		}
		to, flow := get(m.Providers[0].URL)
		if !strings.HasPrefix(to.String(), idp.URL) {
			t.Fatalf("sent to %s", to)
		}
		idp.challenge = to.Query().Get("code_challenge")
		idp.idToken = func(iss string) string {
			claims := idp.claims(iss, extra)
			claims["nonce"] = to.Query().Get("nonce")
			return idp.sign(claims)
		}
		back, _ := get("/api/auth/oidc/callback?code=the-code&state="+to.Query().Get("state"), flow)
		return back.String()
	}
	configure := func(idp *fakeIdP, autoJoin bool) error {
		if err := s.SaveSettings(ctx, SettingsInput{Company: "默认企业", MemberPassword: true, AutoJoin: autoJoin}); err != nil {
			return err
		}
		secret := "s"
		_, err := s.SaveProvider(ctx, ProviderInput{Name: "公司账号", Issuer: idp.URL, ClientID: "client-1", ClientSecret: &secret, Enabled: true})
		return err
	}
	accounts := func() (out string) {
		t.Helper()
		if err := pool.QueryRow(ctx, `select string_agg(u.name || '=' || a.issuer, ',') from oidc_accounts a join users u on u.id = a.user_id`).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}

	before, after := newIdP(t), newIdP(t)
	if err := configure(before, true); err != nil {
		t.Fatal(err)
	}
	email := map[string]any{"name": "李雷", "email": "li@example.com", "email_verified": true}
	if to := login(before, email); to != "/" {
		t.Fatalf("first login: %s", to)
	}
	if to := login(before, nil); to != "/" {
		t.Fatalf("second login: %s", to)
	}

	// 换身份源后，新身份源里 sub 相同的可能是另一个人。
	if err := configure(after, false); err != nil {
		t.Fatal(err)
	}
	if to := login(after, nil); !strings.HasPrefix(to, "/login?error=") {
		t.Fatalf("a subject of the old issuer signed in: %s", to)
	}
	if got := accounts(); got != "李雷="+before.URL {
		t.Fatalf("accounts: %s", got)
	}
	// 邮箱经过验证时仍能认出老成员，他的账号行改成新身份源的。
	if to := login(after, email); to != "/" {
		t.Fatalf("login by verified email: %s", to)
	}
	if got := accounts(); got != "李雷="+after.URL {
		t.Fatalf("accounts: %s", got)
	}
}

func TestSaveProvider(t *testing.T) {
	s, pool := testService(t)
	ctx := t.Context()
	secret, empty := "first", ""
	in := ProviderInput{Name: "公司账号", Issuer: "https://a.example.com", ClientID: "c", ClientSecret: &secret}
	if _, err := s.SaveProvider(ctx, in); err != nil {
		t.Fatal(err)
	}
	in.Name, in.ClientSecret = "新名字", &empty
	if v, err := s.SaveProvider(ctx, in); err != nil || v.Name != "新名字" || !v.HasSecret {
		t.Fatalf("saving without a secret should keep it: %+v %v", v, err)
	}
	// 密钥不能发给别的地址。
	in.Issuer = "https://b.example.com"
	if _, err := s.SaveProvider(ctx, in); err == nil {
		t.Fatal("the secret moved to another issuer")
	}
	if st, err := s.Settings(ctx); err != nil || st.OIDC.Issuer != "https://a.example.com" || !st.OIDC.HasSecret {
		t.Fatalf("a refused change was saved: %+v %v", st, err)
	}
	in.ClientSecret = &secret
	if _, err := s.SaveProvider(ctx, in); err != nil {
		t.Fatal(err)
	}
	// 没有密钥的客户端可以直接换地址。
	if _, err := pool.Exec(ctx, `update oidc_provider set client_secret = null`); err != nil {
		t.Fatal(err)
	}
	in.Issuer, in.ClientSecret = "https://c.example.com", nil
	if _, err := s.SaveProvider(ctx, in); err != nil {
		t.Fatal(err)
	}
	st, err := s.Settings(ctx)
	if err != nil || st.OIDC == nil || st.OIDC.Issuer != in.Issuer {
		t.Fatalf("settings: %+v %v", st, err)
	}

	if _, err := pool.Exec(ctx, `with u as (insert into users (name) values ('甲') returning id) insert into oidc_accounts select id, $1, 's' from u`, in.Issuer); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteProvider(ctx); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := pool.QueryRow(ctx, `select count(*) from oidc_accounts`).Scan(&left); err != nil || left != 0 {
		t.Fatalf("%d accounts left, %v", left, err)
	}
	if st, err := s.Settings(ctx); err != nil || st.OIDC != nil {
		t.Fatalf("settings: %+v %v", st, err)
	}
	if st, err := s.Settings(ctx); err != nil || !st.AutoJoin || len(st.AllowedDomains) != 0 {
		t.Fatalf("default settings: %+v %v", st, err)
	}
	if err := s.SaveSettings(ctx, SettingsInput{Company: "默认企业", MemberPassword: true, AutoJoin: false, AllowedDomains: []string{"@Example.COM"}}); err != nil {
		t.Fatal(err)
	}
	if st, err := s.Settings(ctx); err != nil || st.AutoJoin || len(st.AllowedDomains) != 1 || st.AllowedDomains[0] != "example.com" {
		t.Fatalf("saved settings: %+v %v", st, err)
	}
	if err := s.SaveSettings(ctx, SettingsInput{Company: "默认企业", MemberPassword: true, AutoJoin: true, AllowedDomains: []string{"a@b.com"}}); err == nil {
		t.Fatal("accepted bad domain")
	}
	if err := s.DeleteProvider(ctx); err == nil {
		t.Fatal("deleted twice")
	}
}

func TestProfileShowsWhatIsInUseNow(t *testing.T) {
	s, pool := testService(t)
	ctx := t.Context()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	var id string
	if err := pool.QueryRow(ctx, `insert into users (name) values ('甲') returning id`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	exec(`with a as (insert into agents (name, system_prompt, persona) values ('a', '', '{}') returning id)
 insert into feishu_app (app_id, secret, edition, agent_id) select 'cli_old', 's', 'feishu', id from a`)
	exec(`insert into feishu_accounts values ($1, 'cli_old', 'ou', 'on')`, id)
	exec(`insert into oidc_provider (name, issuer, client_id) values ('公司账号', 'https://a.example.com', 'c')`)
	exec(`insert into oidc_accounts values ($1, 'https://a.example.com', 's')`, id)
	me := &auth.User{ID: id}
	if p, err := s.Profile(ctx, me); err != nil || !p.Feishu.Linked || p.SSO == nil || *p.SSO != "公司账号" {
		t.Fatalf("%+v %v", p, err)
	}
	exec(`update oidc_provider set issuer = 'https://b.example.com'`)
	if err := s.UnlinkFeishu(ctx, me); err == nil {
		t.Fatal("unlinked the only way to sign in")
	}
	exec(`update feishu_app set app_id = 'cli_new'`)
	if p, err := s.Profile(ctx, me); err != nil || p.Feishu.Linked || p.SSO != nil {
		t.Fatalf("a replaced app or issuer still counts: %+v %v", p, err)
	}
}
