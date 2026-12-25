package integrations

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"orvia/internal/feishu"
	"orvia/internal/platform/crypto"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/dbtest"
	"orvia/internal/platform/db/query"
	"orvia/internal/platform/notify"
)

// 接入飞书必须选回复的智能体，不再落到「第一个智能体」上；智能体在校验凭证前检查，不用连飞书。
func TestSaveNeedsAnAgent(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := t.Context()
	if _, err := pool.Exec(ctx, `insert into agents (name, system_prompt, persona) values ('a', 'p', '{}')`); err != nil {
		t.Fatal(err)
	}
	s := New(pool, nil, crypto.New("test"), nil, "")
	for _, id := range []string{"", "not-a-uuid", "00000000-0000-0000-0000-000000000001"} {
		if _, err := s.Save(ctx, ConfigInput{AppID: "cli_test", AppSecret: "secret", AgentID: id}); err == nil {
			t.Errorf("saved Feishu with agent %q", id)
		}
	}
	if _, err := query.New(pool).FeishuApp(ctx); !db.NoRows(err) {
		t.Fatalf("an app was saved: %v", err)
	}
}

// anyBot 顶替飞书开放平台：什么凭据都通过检查，记下请求用的应用。
type anyBot struct {
	apps []string
	// 检查凭据时执行一次，用来模拟别的管理员同时在改。
	during func()
}

func (b *anyBot) RoundTrip(r *http.Request) (*http.Response, error) {
	body := `{"code": 0, "tenant_access_token": "t", "expire": 7200, "bot": {"open_id": "ou_bot", "app_name": "机器人"}}`
	if strings.HasSuffix(r.URL.Path, "/tenant_access_token/internal") {
		var in struct {
			AppID     string `json:"app_id"`
			AppSecret string `json:"app_secret"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		b.apps = append(b.apps, in.AppID+":"+in.AppSecret)
		if f := b.during; f != nil {
			b.during = nil
			f()
		}
	}
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}

func TestReplacingTheFeishuApp(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := t.Context()
	bot := &anyBot{}
	original := http.DefaultTransport
	http.DefaultTransport = bot
	t.Cleanup(func() { http.DefaultTransport = original })

	var agent, user string
	if err := pool.QueryRow(ctx, `insert into agents (name, system_prompt, persona) values ('a', 'p', '{}') returning id`).Scan(&agent); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `insert into users (name) values ('甲') returning id`).Scan(&user); err != nil {
		t.Fatal(err)
	}
	box := crypto.New("test")
	fs := feishu.NewService(pool, box)
	s := New(pool, fs, box, notify.New(pool), "")
	save := func(in ConfigInput) *Detail {
		t.Helper()
		d, err := s.Save(ctx, in)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	tokens := func() (n int) {
		t.Helper()
		if err := pool.QueryRow(ctx, `select count(*) from feishu_tokens`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	if d := save(ConfigInput{AppID: "cli_a", AppSecret: "sa", AgentID: agent}); !d.Configured || d.Bot == nil || fs.AppID() != "cli_a" {
		t.Fatalf("%+v", d)
	}
	if _, err := pool.Exec(ctx, `insert into feishu_tokens (user_id, access_token, expires_at) values ($1, 't', now())`, user); err != nil {
		t.Fatal(err)
	}
	off := false
	save(ConfigInput{Enabled: &off})
	save(ConfigInput{AppSecret: "sa2"})
	if _, err := fs.Current(); !errors.Is(err, feishu.ErrNotConfigured) || tokens() != 1 {
		t.Fatalf("same app: %v, %d tokens", err, tokens())
	}
	// 旧应用的密钥不能用在新应用上。
	if _, err := s.Save(ctx, ConfigInput{AppID: "cli_b"}); err == nil {
		t.Fatal("replaced the app without its secret")
	}
	save(ConfigInput{AppID: "cli_b", AppSecret: "sb"})
	if fs.AppID() != "cli_b" || tokens() != 0 {
		t.Fatalf("app %s, %d tokens", fs.AppID(), tokens())
	}
	if last := bot.apps[len(bot.apps)-1]; last != "cli_b:sb" {
		t.Fatalf("still calling Feishu as %s", last)
	}
}

func TestSaveDuringAnotherChange(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := t.Context()
	bot := &anyBot{}
	original := http.DefaultTransport
	http.DefaultTransport = bot
	t.Cleanup(func() { http.DefaultTransport = original })
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	state := func() (out string) {
		t.Helper()
		if err := pool.QueryRow(ctx, `select concat_ws(' ', f.app_id, a.name, f.enabled, (select count(*) from feishu_tokens)) from feishu_app f join agents a on a.id = f.agent_id`).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	box := crypto.New("test")
	s := New(pool, feishu.NewService(pool, box), box, notify.New(pool), "")
	exec(`insert into users (name) values ('甲')`)
	exec(`insert into agents (name, system_prompt, persona) values ('a', 'p', '{}'), ('b', 'p', '{}')`)
	exec(`insert into feishu_app (app_id, secret, edition, agent_id) select 'cli_a', $1, 'feishu', id from agents where name = 'a'`, box.Encrypt("sa"))
	// other 是别的管理员的修改：换了应用和智能体，停用，员工又在新应用下授权过。
	other := func() {
		exec(`update feishu_app set app_id = 'cli_b', secret = $1, enabled = false, agent_id = (select id from agents where name = 'b')`, box.Encrypt("sb"))
		exec(`insert into feishu_tokens (user_id, access_token, expires_at) select id, 't', now() from users`)
	}

	// 表单只改了版本：检查过的是旧应用的凭据，不能算在新应用上。
	bot.during = other
	if _, err := s.Save(ctx, ConfigInput{Edition: feishu.EditionLark}); err == nil {
		t.Fatal("saved credentials nobody checked")
	}
	if got := state(); got != "cli_b b f 1" {
		t.Fatalf("a refused save changed the app: %s", got)
	}

	// 表单重新填了旧应用：开始时没换应用，保存时却换了，要清空令牌；没填的智能体和启用状态用最新的。
	exec(`delete from feishu_tokens`)
	exec(`update feishu_app set app_id = 'cli_a', enabled = true, agent_id = (select id from agents where name = 'a')`)
	bot.during = other
	if _, err := s.Save(ctx, ConfigInput{AppID: "cli_a", AppSecret: "sa"}); err != nil {
		t.Fatal(err)
	}
	if got := state(); got != "cli_a b f 0" {
		t.Fatalf("after replacing the app back: %s", got)
	}
}
