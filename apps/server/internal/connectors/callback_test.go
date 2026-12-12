package connectors

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"orvia/internal/auth"
	"orvia/internal/feishu"
	"orvia/internal/platform/config"
	"orvia/internal/platform/crypto"
	"orvia/internal/platform/db"
)

// 回归：回调以前只验 state 的签名。跳到授权服务器的地址被转发给别人后，别人用自己的账号同意，他的令牌会存到发起人名下。
// 需要通过 ORVIA_TEST_DATABASE_URL 指定一个空数据库。
func TestCallbackOnlyForInitiator(t *testing.T) {
	url := os.Getenv("ORVIA_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set ORVIA_TEST_DATABASE_URL to an empty database")
	}
	ctx := context.Background()
	pool, err := db.Open(ctx, url, 5)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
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

	var tenant, owner, other, connector string
	must(pool.QueryRow(ctx, `insert into tenants (slug, name) values ('cb-' || gen_random_uuid(), 't') returning id`).Scan(&tenant))
	must(pool.QueryRow(ctx, `insert into users (tenant_id, name) values ($1, '张三') returning id`, tenant).Scan(&owner))
	must(pool.QueryRow(ctx, `insert into users (tenant_id, name) values ($1, '李四') returning id`, tenant).Scan(&other))
	oauth, _ := json.Marshal(oauthConfig{AuthorizationEndpoint: srv.URL + "/authorize", TokenEndpoint: srv.URL + "/token", ClientID: "orvia", Manual: true})
	must(pool.QueryRow(ctx, `insert into connectors (tenant_id, slug, name, url, auth, oauth) values ($1, 'crm', 'CRM', $2, 'user_oauth', $3) returning id`,
		tenant, srv.URL+"/mcp", oauth).Scan(&connector))

	box := crypto.New("test")
	s := New(pool, box, feishu.NewService(pool, box, &config.Config{}), "http://orvia.test")
	state := box.Sign(map[string]any{"c": connector, "u": owner, "v": box.Encrypt("verifier")}, time.Minute)
	saved := func() int {
		var n int
		must(pool.QueryRow(ctx, `select count(*) from connector_tokens where connector_id = $1`, connector).Scan(&n))
		return n
	}

	for name, me := range map[string]*auth.User{"not signed in": nil, "someone else": {ID: other, TenantID: tenant}} {
		if _, err := s.CompleteAuthorization(ctx, me, "code", state); err == nil {
			t.Errorf("%s: callback accepted", name)
		}
	}
	if n := exchanges.Load(); n != 0 || saved() != 0 {
		t.Fatalf("refused callbacks still exchanged %d codes and saved %d tokens", n, saved())
	}

	if _, err := s.CompleteAuthorization(ctx, &auth.User{ID: owner, TenantID: tenant}, "code", state); err != nil {
		t.Fatal(err)
	}
	var holder string
	must(pool.QueryRow(ctx, `select user_id from connector_tokens where connector_id = $1`, connector).Scan(&holder))
	if holder != owner {
		t.Fatalf("token saved for %s, want the initiator %s", holder, owner)
	}
}
