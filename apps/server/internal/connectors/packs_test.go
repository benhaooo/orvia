package connectors

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"orvia/internal/feishu"
	"orvia/internal/platform/crypto"
	"orvia/internal/platform/db/dbtest"
	"orvia/internal/platform/db/query"
	"orvia/internal/tools"
)

func TestFeishuPack(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.Pool(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	var older, agent, member, other string
	// 先建的智能体不回复飞书消息，自动打开的飞书工具不能落到它身上。
	must(pool.QueryRow(ctx, `insert into agents (name, system_prompt, persona, tools) values ('older', 'p', '{}', '["current_time"]') returning id`).Scan(&older))
	must(pool.QueryRow(ctx, `insert into agents (name, system_prompt, persona, tools) values ('a', 'p', '{}', '["current_time"]') returning id`).Scan(&agent))
	_, err := pool.Exec(ctx, `insert into feishu_app (app_id, secret, edition, agent_id) values ('cli_pack', 's', 'feishu', $1)`, agent)
	must(err)
	must(pool.QueryRow(ctx, `insert into users (name) values ('甲') returning id`).Scan(&member))
	must(pool.QueryRow(ctx, `insert into users (name) values ('乙') returning id`).Scan(&other))

	box := crypto.New("test")
	s := New(pool, box, feishu.NewService(pool, box), "http://orvia.test")
	must(s.syncFeishuPack(ctx))
	must(s.syncFeishuPack(ctx)) // 验证重复同步的幂等性
	q := query.New(pool)
	c, err := q.PackConnectorRow(ctx, feishu.PackKind)
	must(err)
	rows, err := q.ConnectorTools(ctx, c.ID)
	must(err)
	if len(rows) != len(feishu.Pack) {
		t.Fatalf("%d pack tools, want %d", len(rows), len(feishu.Pack))
	}
	for _, r := range rows {
		if !r.Enabled || r.Key != r.Name {
			t.Errorf("%s: pack tools start on and keep their bare name: %+v", r.Name, r)
		}
	}
	a, err := q.AgentByID(ctx, agent)
	must(err)
	for _, want := range []string{"search_docs", "read_doc", "read_chat"} {
		if !slices.Contains(toolNames(a.Tools), want) {
			t.Errorf("the agent bound to Feishu should get %s when Feishu is connected: %s", want, a.Tools)
		}
	}
	if o, err := q.AgentByID(ctx, older); err != nil || slices.Contains(toolNames(o.Tools), "read_chat") {
		t.Errorf("an agent not bound to Feishu got Feishu tools: %s %v", o.Tools, err)
	}
	if slices.Contains(toolNames(a.Tools), "send_message") {
		t.Error("only reading tools are added on their own")
	}

	// 管理员关闭其中一个工具。
	_, err = s.UpdateTools(ctx, c.ID, []ToolUpdate{{Name: "read_chat", Enabled: false, Label: "读取聊天记录"}})
	must(err)
	on, err := q.EnabledPackTools(ctx, feishu.PackKind)
	must(err)
	if slices.Contains(on, "read_chat") || !slices.Contains(feishu.ScopesFor(on), "search:docs:read") || slices.Contains(feishu.ScopesFor(on), "im:message:readonly") {
		t.Errorf("scopes should follow the tools that are on: %v", feishu.ScopesFor(on))
	}
	if err := s.Delete(ctx, c.ID); err == nil {
		t.Error("a pack can't be deleted")
	}

	// 甲关联了飞书，乙没有。
	_, err = pool.Exec(ctx, `insert into feishu_accounts (user_id, app_id, open_id) values ($1, 'cli_pack', 'ou_jia')`, member)
	must(err)
	names := []string{"current_time", "search_docs", "read_chat", "send_message", "save_to_feishu"}
	got := func(userID string, unattended bool) ([]string, map[string]bool, string) {
		rt := s.ForRun(ctx, &tools.Context{UserID: userID, Kind: "feishu_group"}, names, unattended, &tools.Deps{})
		var out []string
		for _, x := range rt.Tools {
			out = append(out, x.Name)
		}
		return out, rt.Granted, rt.Prompt
	}
	built, granted, prompt := got(member, false)
	if !slices.Equal(built, []string{"search_docs", "send_message"}) || !granted["save_to_feishu"] {
		t.Errorf("member gets %v, granted %v", built, granted)
	}
	// 回归：以前按提问的人过滤，群聊里换人发言，工具列表和「接入的系统」说明跟着变，请求开头的缓存从头失效。
	otherBuilt, otherGranted, otherPrompt := got(other, false)
	if !slices.Equal(otherBuilt, built) || !otherGranted["save_to_feishu"] || otherPrompt != prompt {
		t.Errorf("tools differ by who asks: %v %v vs %v %v", built, granted, otherBuilt, otherGranted)
	}
	if built, _, _ := got(member, true); slices.Contains(built, "send_message") {
		t.Error("scheduled runs leave out tools that ask first")
	}
}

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

func toolNames(raw []byte) []string {
	var out []string
	_ = json.Unmarshal(raw, &out)
	return out
}
