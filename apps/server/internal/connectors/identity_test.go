package connectors

import (
	"testing"

	"orvia/internal/platform/crypto"
	"orvia/internal/platform/db/dbtest"
)

// 透传给外部系统的只有当前应用和当前身份源下的账号：换掉的那个里，同样的 ID 可能是另一个人。
func TestPersonCarriesOnlyCurrentAccounts(t *testing.T) {
	ctx := t.Context()
	pool := dbtest.Pool(t)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	var id string
	if err := pool.QueryRow(ctx, `insert into users (name, email) values ('甲', 'jia@example.com') returning id`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	exec(`with a as (insert into agents (name, system_prompt, persona) values ('a', '', '{}') returning id)
 insert into feishu_app (app_id, secret, edition, agent_id) select 'cli_a', 's', 'feishu', id from a`)
	exec(`insert into oidc_provider (name, issuer, client_id) values ('SSO', 'https://a.example.com', 'c')`)
	exec(`insert into feishu_accounts values ($1, 'cli_a', 'ou_1', 'on_1')`, id)
	exec(`insert into oidc_accounts values ($1, 'https://a.example.com', 'sub-1')`, id)
	s := New(pool, crypto.New("test"), nil, "")
	base := Person{UserID: id, Name: "甲", Email: "jia@example.com"}
	want := base
	want.SSOIssuer, want.SSOSubject = "https://a.example.com", "sub-1"
	want.FeishuAppID, want.FeishuOpenID, want.FeishuUnion = "cli_a", "ou_1", "on_1"
	if got := s.PersonOf(ctx, id, "甲"); got != want {
		t.Fatalf("got %+v", got)
	}
	exec(`update feishu_app set app_id = 'cli_b'`)
	exec(`update oidc_provider set issuer = 'https://b.example.com'`)
	if got := s.PersonOf(ctx, id, "甲"); got != base {
		t.Fatalf("after replacing both: %+v", got)
	}
}
