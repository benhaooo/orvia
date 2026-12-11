package connectors

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"testing"

	"orvia/internal/feishu"
	"orvia/internal/platform/config"
	"orvia/internal/platform/crypto"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
	"orvia/internal/tools"
)

// TestFeishuPack 需要通过 ORVIA_TEST_DATABASE_URL 指定一个空数据库。
func TestFeishuPack(t *testing.T) {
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
	var tenant, agent, member, other string
	must(pool.QueryRow(ctx, `insert into tenants (slug, name) values ('pack-' || gen_random_uuid(), 't') returning id`).Scan(&tenant))
	must(pool.QueryRow(ctx, `insert into agents (tenant_id, name, system_prompt, persona, tools) values ($1, 'a', 'p', '{}', '["current_time"]') returning id`, tenant).Scan(&agent))
	_, err = pool.Exec(ctx, `insert into channels (tenant_id, type, name, app_id, settings, agent_id, enabled) values ($1, 'feishu', 'bot', 'cli_pack_' || gen_random_uuid(), '{}', $2, true)`, tenant, agent)
	must(err)
	must(pool.QueryRow(ctx, `insert into users (tenant_id, name) values ($1, '甲') returning id`, tenant).Scan(&member))
	must(pool.QueryRow(ctx, `insert into users (tenant_id, name) values ($1, '乙') returning id`, tenant).Scan(&other))

	box := crypto.New("test")
	s := New(pool, box, feishu.NewService(pool, box, &config.Config{}), "http://orvia.test")
	must(s.syncFeishuPack(ctx, tenant))
	must(s.syncFeishuPack(ctx, tenant)) // 验证重复同步的幂等性
	q := query.New(pool)
	c, err := q.PackConnectorRow(ctx, query.PackConnectorRowParams{TenantID: tenant, Kind: feishu.PackKind})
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
			t.Errorf("the first agent should get %s when Feishu is connected: %s", want, a.Tools)
		}
	}
	if slices.Contains(toolNames(a.Tools), "send_message") {
		t.Error("only reading tools are added on their own")
	}

	// 管理员关闭其中一个工具。
	_, err = s.UpdateTools(ctx, tenant, c.ID, []ToolUpdate{{Name: "read_chat", Enabled: false, Label: "读取聊天记录"}})
	must(err)
	on, err := q.EnabledPackTools(ctx, query.EnabledPackToolsParams{TenantID: tenant, Kind: feishu.PackKind})
	must(err)
	if slices.Contains(on, "read_chat") || !slices.Contains(feishu.ScopesFor(on), "search:docs:read") || slices.Contains(feishu.ScopesFor(on), "im:message:readonly") {
		t.Errorf("scopes should follow the tools that are on: %v", feishu.ScopesFor(on))
	}
	if err := s.Delete(ctx, tenant, c.ID); err == nil {
		t.Error("a pack can't be deleted")
	}

	// 甲关联了飞书，乙没有。
	_, err = pool.Exec(ctx, `insert into external_identities (tenant_id, user_id, provider, app_id, external_id) values ($1, $2, 'feishu', 'cli_pack', 'ou_jia')`, tenant, member)
	must(err)
	names := []string{"current_time", "search_docs", "read_chat", "send_message", "save_to_feishu"}
	got := func(userID string, unattended bool) ([]string, map[string]bool, string) {
		rt := s.ForRun(ctx, &tools.Context{TenantID: tenant, UserID: userID, Kind: "feishu_group"}, names, unattended, &tools.Deps{})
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

func toolNames(raw []byte) []string {
	var out []string
	_ = json.Unmarshal(raw, &out)
	return out
}
