package feishu

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"orvia/internal/platform/crypto"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/dbtest"
)

type fixture struct {
	t    *testing.T
	pool *db.Pool
	box  *crypto.Box
	s    *Service
}

// newFixture 准备好已接入飞书应用 cli_old 的库和服务。
func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{t: t, pool: dbtest.Pool(t), box: crypto.New("test")}
	f.exec(`insert into deployment (name) values ('默认企业')`)
	f.exec(`insert into agents (name, system_prompt, persona) values ('a', 'p', '{}')`)
	f.s = NewService(f.pool, f.box)
	f.use("cli_old")
	return f
}

// use 把当前应用换成 appID。
func (f *fixture) use(appID string) {
	f.t.Helper()
	f.exec(`insert into feishu_app (app_id, secret, edition, agent_id) select $1, $2, 'feishu', id from agents
 on conflict (id) do update set app_id = excluded.app_id, secret = excluded.secret, enabled = true`, appID, f.box.Encrypt("secret-of-"+appID))
	f.reload()
}

func (f *fixture) reload() {
	f.t.Helper()
	if err := f.s.Reload(f.t.Context()); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) exec(sql string, args ...any) {
	f.t.Helper()
	if _, err := f.pool.Exec(f.t.Context(), sql, args...); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) scalar(sql string, args ...any) string {
	f.t.Helper()
	var v string
	if err := f.pool.QueryRow(f.t.Context(), sql, args...).Scan(&v); err != nil {
		f.t.Fatal(err)
	}
	return v
}

func (f *fixture) user(name string) string {
	f.t.Helper()
	return f.scalar(`insert into users (name) values ($1) returning id`, name)
}

// roundTrip 顶替访问飞书的 HTTP 客户端，测试不连外网。
type roundTrip func(*http.Request) (int, any)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) {
	status, body := f(r)
	raw, _ := json.Marshal(body)
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(string(raw))), Request: r}, nil
}

func fakeFeishu(t *testing.T, f roundTrip) {
	t.Helper()
	original := http.DefaultTransport
	http.DefaultTransport = f
	t.Cleanup(func() { http.DefaultTransport = original })
}
