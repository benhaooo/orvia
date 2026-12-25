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
type anyBot struct{ apps []string }

func (b *anyBot) RoundTrip(r *http.Request) (*http.Response, error) {
	body := `{"code": 0, "tenant_access_token": "t", "expire": 7200, "bot": {"open_id": "ou_bot", "app_name": "机器人"}}`
	if strings.HasSuffix(r.URL.Path, "/tenant_access_token/internal") {
		var in struct {
			AppID     string `json:"app_id"`
			AppSecret string `json:"app_secret"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		b.apps = append(b.apps, in.AppID+":"+in.AppSecret)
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
