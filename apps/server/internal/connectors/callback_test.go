package connectors

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"orvia/internal/auth"
	"orvia/internal/feishu"
	"orvia/internal/platform/crypto"
	"orvia/internal/platform/db/dbtest"
)

// 回归：回调以前只验 state 的签名。跳到授权服务器的地址被转发给别人后，别人用自己的账号同意，他的令牌会存到发起人名下。
func TestCallbackOnlyForInitiator(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.Pool(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}

	var exchanges atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		exchanges.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok", "token_type": "Bearer"})
	}))
	defer srv.Close()

	var owner, other, connector string
	must(pool.QueryRow(ctx, `insert into users (name) values ('张三') returning id`).Scan(&owner))
	must(pool.QueryRow(ctx, `insert into users (name) values ('李四') returning id`).Scan(&other))
	oauth, _ := json.Marshal(oauthConfig{AuthorizationEndpoint: srv.URL + "/authorize", TokenEndpoint: srv.URL + "/token", ClientID: "orvia", Manual: true})
	must(pool.QueryRow(ctx, `insert into connectors (slug, name, url, auth, oauth) values ('crm', 'CRM', $1, 'user_oauth', $2) returning id`,
		srv.URL+"/mcp", oauth).Scan(&connector))

	box := crypto.New("test")
	s := New(pool, box, "http://orvia.test")
	state := box.Sign(map[string]any{"c": connector, "u": owner, "v": box.Encrypt("verifier")}, time.Minute)
	saved := func() int {
		var n int
		must(pool.QueryRow(ctx, `select count(*) from connector_tokens where connector_id = $1`, connector).Scan(&n))
		return n
	}

	for name, me := range map[string]*auth.User{"not signed in": nil, "someone else": {ID: other}} {
		if _, err := s.CompleteAuthorization(ctx, me, "code", state); err == nil {
			t.Errorf("%s: callback accepted", name)
		}
	}
	if n := exchanges.Load(); n != 0 || saved() != 0 {
		t.Fatalf("refused callbacks still exchanged %d codes and saved %d tokens", n, saved())
	}

	if _, err := s.CompleteAuthorization(ctx, &auth.User{ID: owner}, "code", state); err != nil {
		t.Fatal(err)
	}
	var holder string
	must(pool.QueryRow(ctx, `select user_id from connector_tokens where connector_id = $1`, connector).Scan(&holder))
	if holder != owner {
		t.Fatalf("token saved for %s, want the initiator %s", holder, owner)
	}
}

// 回归：授权服务器返回任何错误，以前都显示「已取消授权，没关系」。没有账号、对方故障、配置不对的员工看不出原因，只会反复点授权。
func TestCallbackExplainsRefusal(t *testing.T) {
	box := crypto.New("test")
	h := &Handlers{Connectors: New(nil, box, "http://orvia.test"), Feishu: feishu.NewService(nil, box)}
	for _, tc := range []struct {
		code   string
		status int
		want   string
	}{
		{"access_denied", http.StatusOK, "没有账号或权限"},
		{"server_error", http.StatusBadGateway, "请稍后重试"},
		{"temporarily_unavailable", http.StatusBadGateway, "请稍后重试"},
		{"invalid_scope", http.StatusBadGateway, "检查连接器的配置"},
	} {
		q := url.Values{"error": {tc.code}, "error_description": {"internal detail"}}
		w := httptest.NewRecorder()
		h.callback(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/connectors/oauth/callback?"+q.Encode(), http.NoBody))
		body := w.Body.String()
		if w.Code != tc.status || !strings.Contains(body, tc.want) {
			t.Errorf("%s: %d, page does not say %q", tc.code, w.Code, tc.want)
		}
		if strings.Contains(body, "internal detail") {
			t.Errorf("%s: page shows the raw description", tc.code)
		}
	}
}
