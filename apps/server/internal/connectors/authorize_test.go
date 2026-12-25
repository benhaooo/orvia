package connectors

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"orvia/internal/agent"
	"orvia/internal/platform/crypto"
	"orvia/internal/platform/db/dbtest"
	"orvia/internal/tools"
)

// 没有授权、授权被服务拒绝时，工具返回明确的「缺少授权」，不管要不要先确认；被拒绝的令牌删掉，下次重新授权。
func TestToolsReportMissingAuthorization(t *testing.T) {
	pool := dbtest.Pool(t)
	box := crypto.New("test")
	scalar := func(sql string, args ...any) string {
		t.Helper()
		var v string
		if err := pool.QueryRow(t.Context(), sql, args...).Scan(&v); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return v
	}
	server := demoServer()
	srv := httptest.NewServer(requireHeader(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil), "Authorization", "Bearer good"))
	defer srv.Close()
	me := scalar(`insert into users (name) values ('甲') returning id`)
	id := scalar(`insert into connectors (slug, name, url, transport, auth) values ('wiki', '知识库', $1, 'streamable', 'user_oauth') returning id`, srv.URL)
	for name, confirm := range map[string]bool{"echo": false, "echo2": true} {
		scalar(`insert into connector_tools (connector_id, name, key, label, enabled, read_only, confirm) values ($1, $2, 'wiki__' || $2, '回声', true, true, $3) returning key`, id, name, confirm)
	}
	authorize := func(token string) {
		scalar(`insert into connector_tokens (connector_id, user_id, access_token) values ($1, $2, $3) on conflict (connector_id, user_id) do update set access_token = excluded.access_token returning scope`, id, me, box.Encrypt(token))
	}
	rt := New(pool, box, "https://orvia.test").ForRun(t.Context(), &tools.Context{UserID: me}, []string{"wiki__echo", "wiki__echo2"})
	defer rt.Close()
	plain, confirmed := rt.Tools[0], rt.Tools[1]
	if plain.Prepare != nil || confirmed.Execute != nil {
		t.Fatalf("confirm is not honored: %+v", rt.Tools)
	}
	args := []byte(`{"text":"你好"}`)
	missing := func(err error) bool {
		m, ok := errors.AsType[*agent.UnauthorizedError](err)
		return ok && m.Target == id && m.System == "知识库"
	}

	_, err := plain.Execute(t.Context(), args)
	_, err2 := confirmed.Prepare(t.Context(), args)
	if !missing(err) || !missing(err2) {
		t.Fatalf("never authorized: %v, %v", err, err2)
	}
	authorize("stale")
	if _, err := plain.Execute(t.Context(), args); !missing(err) || scalar(`select count(*)::text from connector_tokens`) != "0" {
		t.Fatalf("rejected token: %v", err)
	}
	authorize("stale")
	p, err := confirmed.Prepare(t.Context(), args)
	if err != nil || p.Title != "知识库 · 回声" || !strings.Contains(p.Body, "- text：你好") {
		t.Fatalf("%+v %v", p, err)
	}
	if _, shown, err := p.Run(t.Context()); !missing(err) || shown != "授权已失效" {
		t.Fatalf("rejected after the confirmation: %q %v", shown, err)
	}
	authorize("good")
	if res, err := plain.Execute(t.Context(), args); err != nil || res.Text != "echo: 你好" {
		t.Fatalf("%+v %v", res, err)
	}
	p, err = confirmed.Prepare(t.Context(), args)
	if err != nil {
		t.Fatal(err)
	}
	// echo2 在服务上不存在，失败的原因写在卡片上。
	if _, shown, err := p.Run(t.Context()); err == nil || missing(err) || shown == "" || !strings.Contains(err.Error(), "知识库 · 回声") {
		t.Fatalf("%q %v", shown, err)
	}
}
