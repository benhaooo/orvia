package feishu

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"orvia/internal/auth"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
	"orvia/internal/platform/tokens"
)

// account 返回成员的账号行，写成 app/open/union。
func (f *fixture) account(userID string) string {
	f.t.Helper()
	return f.scalar(`select coalesce((select concat_ws('/', app_id, open_id, union_id) from feishu_accounts where user_id = $1), '')`, userID)
}

func (f *fixture) member(a Account, name string) (string, error) {
	f.t.Helper()
	return MemberFor(f.t.Context(), f.pool, a, func() string { return name })
}

func TestMemberFollowsThePersonToANewApp(t *testing.T) {
	f := newFixture(t)
	id, err := f.member(Account{"cli_old", "ou_1", "on_1"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := f.scalar(`select name from users where id = $1`, id); got != UnknownName {
		t.Fatalf("name=%s", got)
	}
	// 再来时能查到姓名了，补上。
	if again, err := f.member(Account{"cli_old", "ou_1", "on_1"}, "小王"); err != nil || again != id {
		t.Fatal(again, err)
	}
	if got := f.scalar(`select name from users where id = $1`, id); got != "小王" {
		t.Fatalf("name=%s", got)
	}

	f.use("cli_new")
	moved, err := f.member(Account{"cli_new", "ou_1_new", "on_1"}, "小王")
	if err != nil || moved != id {
		t.Fatalf("same person under the new app: %s %v, want %s", moved, err, id)
	}
	if got := f.account(id); got != "cli_new/ou_1_new/on_1" {
		t.Fatalf("account=%s", got)
	}
	// 新应用里的陌生人还是新成员，哪怕 open_id 和别人在旧应用里的一样。
	if other, err := f.member(Account{"cli_new", "ou_1", "on_2"}, "小李"); err != nil || other == id {
		t.Fatal(other, err)
	}
}

func TestConcurrentFirstMessagesMakeOneMember(t *testing.T) {
	f := newFixture(t)
	type result struct {
		id  string
		err error
	}
	results := make(chan result)
	for range 8 {
		go func() {
			id, err := MemberFor(t.Context(), f.pool, Account{"cli_old", "ou_1", "on_1"}, func() string { return "小王" })
			results <- result{id, err}
		}()
	}
	ids := map[string]bool{}
	for range 8 {
		r := <-results
		if r.err != nil {
			t.Error(r.err)
		}
		ids[r.id] = true
	}
	if n := f.scalar(`select count(*)::text from users`); n != "1" || len(ids) != 1 {
		t.Fatalf("%s members, ids %v", n, ids)
	}
}

func TestDisabledMemberCannotComeInThroughFeishu(t *testing.T) {
	f := newFixture(t)
	id, err := f.member(Account{"cli_old", "ou_1", "on_1"}, "小王")
	if err != nil {
		t.Fatal(err)
	}
	f.exec(`update users set status = 'disabled' where id = $1`, id)
	if _, err := f.member(Account{"cli_old", "ou_1", "on_1"}, "小王"); !errors.Is(err, ErrDisabled) {
		t.Fatalf("by open_id: %v", err)
	}
	f.use("cli_new")
	if _, err := f.member(Account{"cli_new", "ou_new", "on_1"}, "小王"); !errors.Is(err, ErrDisabled) {
		t.Fatalf("by union_id: %v", err)
	}
	if got := f.account(id); got != "cli_old/ou_1/on_1" {
		t.Fatalf("a refused request changed the account to %s", got)
	}
	if n := f.scalar(`select count(*)::text from users`); n != "1" {
		t.Fatalf("a disabled member got a second account: %s members", n)
	}
}

func TestLink(t *testing.T) {
	mine := Account{"cli_new", "ou_1", "on_1"}
	for _, tc := range []struct {
		name string
		// 关联前的情况。me 是正在关联的成员。
		setup func(f *fixture, me string)
		// 拒绝时提示里要有的文字；为空表示应当成功。
		refuse string
	}{
		{name: "new account", setup: func(*fixture, string) {}},
		{name: "already linked to it", setup: func(f *fixture, me string) {
			f.exec(`insert into feishu_accounts values ($1, 'cli_new', 'ou_1', 'on_1')`, me)
		}},
		{name: "linked to another account", refuse: "已经关联了另一个飞书账号", setup: func(f *fixture, me string) {
			f.exec(`insert into feishu_accounts values ($1, 'cli_new', 'ou_other', 'on_other')`, me)
		}},
		// 换应用后老成员的旧行还在，重新关联要覆盖它，不能撞主键。
		{name: "same person under the old app", setup: func(f *fixture, me string) {
			f.exec(`insert into feishu_accounts values ($1, 'cli_old', 'ou_old', 'on_1')`, me)
		}},
		{name: "another account under the old app", setup: func(f *fixture, me string) {
			f.exec(`insert into feishu_accounts values ($1, 'cli_old', 'ou_old', 'on_other')`, me)
		}},
		{name: "belongs to a bot-made member", setup: func(f *fixture, _ string) {
			f.exec(`insert into feishu_accounts values ($1, 'cli_new', 'ou_1', 'on_1')`, f.user("机器人建的"))
		}},
		{name: "belongs to a bot-made member of the old app", setup: func(f *fixture, me string) {
			f.exec(`insert into feishu_accounts values ($1, 'cli_old', 'ou_old', 'on_1')`, f.user("机器人建的"))
			f.exec(`insert into feishu_accounts values ($1, 'cli_old', 'ou_mine', 'on_mine')`, me)
		}},
		{name: "belongs to a formal member", refuse: "已经属于成员「正式成员」", setup: func(f *fixture, _ string) {
			other := f.user("正式成员")
			f.exec(`update users set email = 'a@example.com' where id = $1`, other)
			f.exec(`insert into feishu_accounts values ($1, 'cli_new', 'ou_1', 'on_1')`, other)
		}},
		{name: "belongs to a formal member of the old app", refuse: "已经属于成员「正式成员」", setup: func(f *fixture, _ string) {
			other := f.user("正式成员")
			f.exec(`insert into feishu_accounts values ($1, 'cli_old', 'ou_old', 'on_1')`, other)
			f.exec(`insert into oidc_accounts values ($1, 'https://id.example.com', 's')`, other)
		}},
		{name: "belongs to a disabled member", refuse: "已被停用", setup: func(f *fixture, _ string) {
			other := f.user("机器人建的")
			f.exec(`update users set status = 'disabled' where id = $1`, other)
			f.exec(`insert into feishu_accounts values ($1, 'cli_new', 'ou_1', 'on_1')`, other)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			f.use("cli_new")
			me := f.user("我")
			tc.setup(f, me)
			const snapshot = `select coalesce(json_agg(a order by user_id), '[]')::text || (select count(*) from users) from feishu_accounts a`
			before := f.scalar(snapshot)
			err := inApp(t.Context(), f.pool, mine.AppID, func(q *query.Queries) error { return link(t.Context(), q, me, mine) })
			if tc.refuse != "" {
				if err == nil || !strings.Contains(err.Error(), tc.refuse) {
					t.Fatalf("err=%v", err)
				}
				if after := f.scalar(snapshot); after != before {
					t.Fatalf("a refused link changed accounts and members from %s to %s", before, after)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := f.account(me); got != "cli_new/ou_1/on_1" {
				t.Fatalf("account=%s", got)
			}
			if n := f.scalar(`select count(*)::text from users`); n != "1" {
				t.Fatalf("%s members left", n)
			}
		})
	}
}

func noToolScopes(context.Context) ([]Scope, error) { return nil, nil }

// 登录和关联只要基础权限：工具的权限可能还没在开放平台开通，带上就登录不了。
func TestOnlyToolAccessAsksForToolScopes(t *testing.T) {
	f := newFixture(t)
	ua := NewUserAuth(f.pool, f.box, f.s, "http://orvia.test", func(context.Context) ([]Scope, error) {
		return []Scope{{"search:docs:read", "搜索云文档"}}, nil
	})
	ctx, me := t.Context(), f.user("我")
	tool, err := url.Parse(ua.Link(me))
	if err != nil {
		t.Fatal(err)
	}
	for link, want := range map[string]string{
		ua.LoginURL(ctx, "/"):                       "offline_access auth:user.id:read",
		ua.LinkURL(ctx, me):                         "offline_access auth:user.id:read",
		ua.AuthorizeURL(ctx, tool.Query().Get("s")): "offline_access auth:user.id:read search:docs:read",
	} {
		u, err := url.Parse(link)
		if err != nil || u.Query().Get("scope") != want {
			t.Errorf("%s asks for %q, want %q", link, u.Query().Get("scope"), want)
		}
	}
}

func TestStateFromAReplacedAppIsRefused(t *testing.T) {
	f := newFixture(t)
	fakeFeishu(t, func(r *http.Request) (int, any) {
		t.Errorf("asked Feishu: %s", r.URL)
		return http.StatusInternalServerError, nil
	})
	ua := NewUserAuth(f.pool, f.box, f.s, "http://orvia.test", noToolScopes)
	me := f.user("我")
	ctx := t.Context()
	stateOf := func(link string) string {
		u, err := url.Parse(link)
		if err != nil {
			t.Fatal(err)
		}
		return u.Query().Get("state") + u.Query().Get("s")
	}
	states := map[string]string{
		"login":       stateOf(ua.LoginURL(ctx, "/")),
		"link":        stateOf(ua.LinkURL(ctx, me)),
		"tool access": stateOf(ua.Link(me)),
	}
	for name, state := range states {
		if ua.AuthorizeURL(ctx, state) == "" {
			t.Fatalf("%s: refused before the app changed", name)
		}
	}
	f.use("cli_new")
	for name, state := range states {
		if u := ua.AuthorizeURL(ctx, state); u != "" {
			t.Errorf("%s: still leads to %s", name, u)
		}
		if _, err := ua.Complete(ctx, "code", state, me); !errors.Is(err, errAppChanged) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if n := f.scalar(`select (select count(*) from users) || '/' || (select count(*) from feishu_accounts)`); n != "1/0" {
		t.Errorf("members/accounts: %s", n)
	}
}

func TestLoginThroughFeishu(t *testing.T) {
	f := newFixture(t)
	ua := NewUserAuth(f.pool, f.box, f.s, "http://orvia.test", noToolScopes)
	appID := "cli_old"
	fakeFeishu(t, func(r *http.Request) (int, any) {
		if r.URL.Path == "/oauth/v3/token" {
			_ = r.ParseForm()
			if r.Form.Get("client_id") != appID || r.Form.Get("client_secret") != "secret-of-"+appID {
				t.Errorf("token request for %s signed as %s", appID, r.Form.Get("client_id"))
			}
			return http.StatusOK, map[string]any{"access_token": "token-of-" + appID, "expires_in": 7200}
		}
		return http.StatusOK, map[string]any{"data": map[string]string{"open_id": "ou_" + appID, "union_id": "on_1", "name": "小王"}}
	})
	login := func() (*AuthResult, error) {
		u, err := url.Parse(ua.LoginURL(t.Context(), "/"))
		if err != nil {
			t.Fatal(err)
		}
		return ua.Complete(t.Context(), "code", u.Query().Get("state"), "")
	}
	first, err := login()
	if err != nil {
		t.Fatal(err)
	}
	appID = "cli_new"
	f.use(appID)
	f.exec(`delete from feishu_tokens`)
	second, err := login()
	if err != nil || second.UserID != first.UserID {
		t.Fatalf("the same person under the new app: %+v %v", second, err)
	}
	if token, err := tokens.Access(t.Context(), f.pool, f.box, grant{ua, first.UserID}); err != nil || token != "token-of-cli_new" {
		t.Fatalf("token=%s %v", token, err)
	}
	f.exec(`update users set status = 'disabled'`)
	if _, err := login(); err == nil || !strings.Contains(err.Error(), "已被停用") {
		t.Fatalf("disabled member signed in: %v", err)
	}
}

// 应用在回调请求飞书的途中换掉：建号、合并、存令牌要么都生效，要么都不生效，也不能把已换到新应用的账号写回旧应用。
func TestAppReplacedDuringTheCallback(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(f *fixture, me string)
		link  func(a *UserAuth, me string) string
	}{
		{name: "login of a new person", setup: func(*fixture, string) {}, link: func(a *UserAuth, _ string) string { return a.LoginURL(t.Context(), "/") }},
		{name: "login of a member already under the new app", setup: func(f *fixture, me string) {
			f.exec(`insert into feishu_accounts values ($1, 'cli_new', 'ou_new', 'on_1')`, me)
		}, link: func(a *UserAuth, _ string) string { return a.LoginURL(t.Context(), "/") }},
		{name: "link that merges", setup: func(f *fixture, _ string) {
			f.exec(`insert into feishu_accounts values ($1, 'cli_old', 'ou_1', 'on_1')`, f.user("机器人建的"))
		}, link: func(a *UserAuth, me string) string { return a.LinkURL(t.Context(), me) }},
		{name: "tool access", setup: func(f *fixture, me string) {
			f.exec(`insert into feishu_accounts values ($1, 'cli_old', 'ou_1', 'on_1')`, me)
		}, link: func(a *UserAuth, me string) string { return a.Link(me) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			ua := NewUserAuth(f.pool, f.box, f.s, "http://orvia.test", noToolScopes)
			me := f.user("我")
			tc.setup(f, me)
			fakeFeishu(t, func(r *http.Request) (int, any) {
				if r.URL.Path == "/oauth/v3/token" {
					return http.StatusOK, map[string]any{"access_token": "at", "expires_in": 7200}
				}
				// 别的进程换掉了应用，这个进程还没有收到通知。
				f.exec(`update feishu_app set app_id = 'cli_new'`)
				return http.StatusOK, map[string]any{"data": map[string]string{"open_id": "ou_1", "union_id": "on_1", "name": "新名字"}}
			})
			u, err := url.Parse(tc.link(ua, me))
			if err != nil {
				t.Fatal(err)
			}
			const snapshot = `select (select json_agg(u order by id)::text from users u) || coalesce((select json_agg(a order by user_id)::text from feishu_accounts a), '') || (select count(*) from feishu_tokens)`
			before := f.scalar(snapshot)
			if _, err := ua.Complete(t.Context(), "code", u.Query().Get("state")+u.Query().Get("s"), me); !errors.Is(err, errAppChanged) {
				t.Fatalf("err=%v", err)
			}
			if after := f.scalar(snapshot); after != before {
				t.Fatalf("changed from\n%s\nto\n%s", before, after)
			}
		})
	}
}

// 令牌表不记应用，靠「写入时锁住当前应用、换应用时清空」保证令牌都属于当前应用。
func TestWritesWaitForTheAppBeingReplaced(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	tx, err := f.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `update feishu_app set app_id = 'cli_new'`); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := MemberFor(ctx, f.pool, Account{"cli_old", "ou_1", "on_1"}, func() string { return "小王" })
		done <- err
	}()
	waitForLock(t, f.pool)
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, ErrAppChanged) {
		t.Fatalf("wrote for the replaced app: %v", err)
	}
	if n := f.scalar(`select (select count(*) from users) || '/' || (select count(*) from feishu_accounts)`); n != "0/0" {
		t.Fatalf("members/accounts: %s", n)
	}
}

// waitForLock 等到这个库里有语句在等行锁。
func waitForLock(t *testing.T, pool *db.Pool) {
	t.Helper()
	for {
		var waiting bool
		err := pool.QueryRow(t.Context(), `select exists (select 1 from pg_stat_activity where datname = current_database() and wait_event_type = 'Lock')`).Scan(&waiting)
		if err != nil {
			t.Fatal(err)
		}
		if waiting {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestOnlyTheCurrentAppCountsAsLinked(t *testing.T) {
	f := newFixture(t)
	me := f.user("我")
	f.exec(`insert into feishu_accounts values ($1, 'cli_old', 'ou_1', 'on_1')`, me)
	q := query.New(f.pool)
	linked := func() (string, bool) {
		id, err := q.FeishuOpenID(t.Context(), me)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			t.Fatal(err)
		}
		all, err := q.LinkedAccounts(t.Context(), me)
		if err != nil {
			t.Fatal(err)
		}
		return id, all.Feishu
	}
	if id, ok := linked(); id != "ou_1" || !ok {
		t.Fatalf("under the current app: %q %v", id, ok)
	}
	f.use("cli_new")
	if id, ok := linked(); id != "" || ok {
		t.Fatalf("under a replaced app: %q %v", id, ok)
	}
}

func TestFeishuJoiningRules(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	ua := NewUserAuth(f.pool, f.box, f.s, "http://orvia.test", noToolScopes)
	sessions := auth.New(f.pool, "http://orvia.test")
	mux := http.NewServeMux()
	(&OAuthHandlers{Auth: ua, Sessions: sessions, Feishu: f.s}).Register(mux)

	currentOpenID, currentUnionID := "ou_stranger", "on_stranger"
	fakeFeishu(t, func(r *http.Request) (int, any) {
		if r.URL.Path == "/oauth/v3/token" {
			return http.StatusOK, map[string]any{"access_token": "at", "expires_in": 7200}
		}
		return http.StatusOK, map[string]any{"data": map[string]string{"open_id": currentOpenID, "union_id": currentUnionID, "name": "访客"}}
	})

	webLogin := func() (int, string) {
		t.Helper()
		u, err := url.Parse(ua.LoginURL(ctx, "/chat"))
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodGet, "/api/feishu/oauth/callback?code=c&state="+url.QueryEscape(u.Query().Get("state")), http.NoBody)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		res := w.Result()
		_ = res.Body.Close()
		return res.StatusCode, res.Header.Get("Location")
	}

	// 1. auto_join 关闭：飞书消息和飞书网页登录都不自动建成员。
	f.exec(`update deployment set auto_join = false, allowed_domains = '{}'`)
	lookupCalled := false
	if _, err := MemberFor(ctx, f.pool, Account{"cli_old", "ou_stranger", "on_stranger"}, func() string {
		lookupCalled = true
		return "访客"
	}); err == nil {
		t.Fatal("MemberFor created member with auto_join off")
	} else if _, ok := errors.AsType[*JoinDeniedError](err); !ok {
		t.Fatalf("MemberFor err=%v, want *JoinDeniedError", err)
	}
	if lookupCalled {
		t.Fatal("lookup should not run when joining is denied")
	}
	status, rawLoc := webLogin()
	if status != http.StatusFound {
		t.Fatalf("web login status=%d", status)
	}
	loc, _ := url.Parse(rawLoc)
	if loc.Path != "/login" || !strings.Contains(loc.Query().Get("error"), "用账号登录后，在个人页面关联飞书") {
		t.Fatalf("web login redirect=%s", rawLoc)
	}
	if n := f.scalar(`select (select count(*) from users) || '/' || (select count(*) from feishu_accounts) || '/' || (select count(*) from feishu_tokens)`); n != "0/0/0" {
		t.Fatalf("denied login wrote data: %s", n)
	}

	// 2. 设了 allowed_domains：飞书不提供验证过的邮箱，不能自动建成员。
	f.exec(`update deployment set auto_join = true, allowed_domains = '{example.com}'`)
	if _, err := MemberFor(ctx, f.pool, Account{"cli_old", "ou_stranger", "on_stranger"}, func() string { return "访客" }); err == nil {
		t.Fatal("MemberFor created member with allowed_domains set")
	} else if _, ok := errors.AsType[*JoinDeniedError](err); !ok {
		t.Fatalf("MemberFor err=%v, want *JoinDeniedError", err)
	}
	status, rawLoc = webLogin()
	loc, _ = url.Parse(rawLoc)
	if status != http.StatusFound || loc.Path != "/login" || !strings.Contains(loc.Query().Get("error"), "指定邮箱域名") || !strings.Contains(loc.Query().Get("error"), "用账号登录后，在个人页面关联飞书") {
		t.Fatalf("web login redirect with domains=%s", rawLoc)
	}
	if n := f.scalar(`select (select count(*) from users) || '/' || (select count(*) from feishu_accounts) || '/' || (select count(*) from feishu_tokens)`); n != "0/0/0" {
		t.Fatalf("denied login with domains wrote data: %s", n)
	}

	// 3. 已有成员不受 auto_join 关闭和 allowed_domains 限制影响（同应用和换应用都正常）。
	f.exec(`update deployment set auto_join = false, allowed_domains = '{example.com}'`)
	existing := f.user("老成员")
	f.exec(`insert into feishu_accounts values ($1, 'cli_old', 'ou_old', 'on_existing')`, existing)
	if id, err := f.member(Account{"cli_old", "ou_old", "on_existing"}, "老成员"); err != nil || id != existing {
		t.Fatalf("existing member via bot: %s %v", id, err)
	}
	currentOpenID, currentUnionID = "ou_old", "on_existing"
	status, rawLoc = webLogin()
	if status != http.StatusFound || rawLoc != "/chat" {
		t.Fatalf("existing member web login: %d %s", status, rawLoc)
	}
	f.use("cli_new")
	currentOpenID = "ou_new"
	if id, err := f.member(Account{"cli_new", "ou_new", "on_existing"}, "老成员"); err != nil || id != existing {
		t.Fatalf("existing member after app change: %s %v", id, err)
	}
	status, rawLoc = webLogin()
	if status != http.StatusFound || rawLoc != "/chat" {
		t.Fatalf("existing member web login after app change: %d %s", status, rawLoc)
	}

	// 4. 停用成员在飞书网页登录时跳回登录页并提示已停用。
	f.exec(`update users set status = 'disabled' where id = $1`, existing)
	status, rawLoc = webLogin()
	loc, _ = url.Parse(rawLoc)
	if status != http.StatusFound || loc.Path != "/login" || !strings.Contains(loc.Query().Get("error"), "已被停用") {
		t.Fatalf("disabled member web login: %d %s", status, rawLoc)
	}
}

// 只有授权工具才让等着的对话接着回答；登录和关联没有拿到工具的权限。停用的成员、别人的飞书账号都不行。
func TestOnlyToolAuthorizationResumes(t *testing.T) {
	f := newFixture(t)
	me := f.user("我")
	f.exec(`insert into feishu_accounts values ($1, 'cli_old', 'ou_me', 'on_me')`, me)
	ua := NewUserAuth(f.pool, f.box, f.s, "http://orvia.test", noToolScopes)
	sessions := auth.New(f.pool, "http://orvia.test")
	var resumed []string
	waiting := true
	mux := http.NewServeMux()
	(&OAuthHandlers{Auth: ua, Sessions: sessions, Feishu: f.s, Authorized: func(_ context.Context, userID, target string) bool {
		resumed = append(resumed, userID+" "+target)
		return waiting
	}}).Register(mux)
	openID := "ou_me"
	fakeFeishu(t, func(r *http.Request) (int, any) {
		if r.URL.Path == "/oauth/v3/token" {
			return http.StatusOK, map[string]any{"access_token": "at", "expires_in": 7200}
		}
		return http.StatusOK, map[string]any{"data": map[string]string{"open_id": openID, "union_id": "on_" + openID, "name": "我"}}
	})
	signedIn := httptest.NewRecorder()
	if err := sessions.Create(t.Context(), signedIn, me); err != nil {
		t.Fatal(err)
	}
	callback := func(link string) *httptest.ResponseRecorder {
		t.Helper()
		u, err := url.Parse(link)
		if err != nil {
			t.Fatal(err)
		}
		state := u.Query().Get("state") + u.Query().Get("s")
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/feishu/oauth/callback?code=c&state="+url.QueryEscape(state), http.NoBody)
		req.AddCookie(signedIn.Result().Cookies()[0])
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		return w
	}

	for _, link := range []string{ua.LoginURL(t.Context(), "/"), ua.LinkURL(t.Context(), me)} {
		if w := callback(link); w.Code != http.StatusFound || len(resumed) != 0 {
			t.Fatalf("%d, resumed %v", w.Code, resumed)
		}
	}
	openID = "ou_other"
	if w := callback(ua.Link(me)); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "不是发给你的") || len(resumed) != 0 {
		t.Fatalf("someone else: %d, resumed %v", w.Code, resumed)
	}
	openID = "ou_me"
	if w := callback(ua.Link(me)); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "会接着回答刚才的问题") || len(resumed) != 1 || resumed[0] != me+" feishu" {
		t.Fatalf("%d, resumed %v, %s", w.Code, resumed, w.Body)
	}
	waiting = false
	if w := callback(ua.Link(me)); !strings.Contains(w.Body.String(), "可以回到对话里继续了") {
		t.Fatal(w.Body)
	}
	resumed = nil
	f.exec(`delete from feishu_tokens`)
	f.exec(`update users set status = 'disabled'`)
	if w := callback(ua.Link(me)); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "已被停用") || len(resumed) != 0 || f.scalar(`select count(*)::text from feishu_tokens`) != "0" {
		t.Fatalf("disabled member: %d, resumed %v", w.Code, resumed)
	}
}

func TestAsUser(t *testing.T) {
	f := newFixture(t)
	me := f.user("我")
	ua := NewUserAuth(f.pool, f.box, f.s, "http://orvia.test", noToolScopes)
	call := func(code int) error {
		return ua.AsUser(t.Context(), me, func(token string) error {
			if token != "at" {
				t.Errorf("token %q", token)
			}
			if code == 0 {
				return nil
			}
			return &Error{Code: code}
		})
	}
	if err := call(0); !errors.Is(err, tokens.ErrUnauthorized) || errors.Is(err, ErrScopeMissing) {
		t.Fatalf("never authorized: %v", err)
	}
	if err := (grant{ua, me}).Save(t.Context(), query.New(f.pool), tokens.Seal(f.box, &tokens.Issued{AccessToken: "at"})); err != nil {
		t.Fatal(err)
	}
	if err := call(0); err != nil {
		t.Fatal(err)
	}
	if err := call(230002); Code(err) != 230002 {
		t.Fatalf("an ordinary error: %v", err)
	}
	// 缺少权限时令牌还有用，不删。
	if err := call(CodeScopeMissing); !errors.Is(err, ErrScopeMissing) || !errors.Is(err, tokens.ErrUnauthorized) || f.scalar(`select count(*)::text from feishu_tokens`) != "1" {
		t.Fatalf("scope missing: %v", err)
	}
	if err := call(99991668); !errors.Is(err, tokens.ErrUnauthorized) || errors.Is(err, ErrScopeMissing) || f.scalar(`select count(*)::text from feishu_tokens`) != "0" {
		t.Fatalf("token rejected: %v", err)
	}
}

// 回归：飞书内部错误或限流时，以前当作拒绝，删掉员工还有效的授权。只有明确说刷新令牌不能用时才删。
func TestOnlyARefusedRefreshDropsTheFeishuAuthorization(t *testing.T) {
	f := newFixture(t)
	me := f.user("我")
	ua := NewUserAuth(f.pool, f.box, f.s, "http://orvia.test", noToolScopes)
	var status int
	var body map[string]any
	fakeFeishu(t, func(*http.Request) (int, any) { return status, body })
	access := func() error { return ua.AsUser(t.Context(), me, func(string) error { return nil }) }
	for _, c := range []struct {
		name    string
		status  int
		body    map[string]any
		refused bool
	}{
		{"expired", 400, map[string]any{"code": 20037, "error": "invalid_grant"}, true},
		{"revoked", 400, map[string]any{"code": 20064}, true},
		{"already used", 400, map[string]any{"code": 20073}, true},
		{"standard code only", 400, map[string]any{"error": "invalid_grant"}, true},
		{"internal error", 500, map[string]any{"code": 20050, "error": "server_error"}, false},
		{"internal error with 200", 200, map[string]any{"code": 20050}, false},
		{"unavailable", 503, map[string]any{"code": 20072, "error": "temporarily_unavailable"}, false},
		{"unavailable with a misleading code", 503, map[string]any{"code": 20037}, false},
		{"rate limited", 429, map[string]any{"code": 99991400}, false},
		{"rate limited with 400", 400, map[string]any{"code": 99991400}, false},
		{"wrong app secret", 400, map[string]any{"code": 20002, "error": "invalid_client"}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			status, body = c.status, c.body
			if err := (grant{ua, me}).Save(t.Context(), ua.q, tokens.Seal(f.box, &tokens.Issued{AccessToken: "旧的", ExpiresIn: 60, RefreshToken: "r", RefreshTokenExpiresIn: 86400, Scope: "search:docs:read"})); err != nil {
				t.Fatal(err)
			}
			if err := access(); err == nil || errors.Is(err, tokens.ErrUnauthorized) != c.refused {
				t.Errorf("err = %v", err)
			}
			if left := f.scalar(`select count(*)::text from feishu_tokens`); (left == "0") != c.refused {
				t.Errorf("%s authorizations left", left)
			}
		})
	}
	status, body = 200, map[string]any{"code": 0, "access_token": "新的", "expires_in": 7200}
	if err := access(); err != nil {
		t.Fatal(err)
	}
	if got := f.scalar(`select concat_ws(' ', scope, refresh_token is not null, refresh_expires_at > now() + interval '23 hours', expires_at > now() + interval '1 hour') from feishu_tokens`); got != "search:docs:read t t t" {
		t.Fatal(got)
	}
}
