package admin

import (
	"slices"
	"testing"

	"orvia/internal/connectors"
	"orvia/internal/platform/db/dbtest"
	"orvia/internal/tools"
)

func TestFeishuInCatalogAndAudit(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := t.Context()
	exec := func(sql string) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	s := New(pool, connectors.New(pool, nil, nil, ""), nil)
	if c, err := s.Tools(ctx); err != nil || c.Feishu != nil || len(c.General) == 0 {
		t.Fatalf("Feishu tools offered before it is connected: %+v %v", c, err)
	}
	exec(`with a as (insert into agents (name, system_prompt, persona) values ('a', '', '{}') returning id)
 insert into feishu_app (app_id, secret, edition, agent_id) select 'cli_a', 's', 'feishu', id from a`)
	exec(`insert into tool_settings values ('read_chat', false, '')`)
	c, err := s.Tools(ctx)
	if err != nil || len(c.Feishu) != len(tools.Feishu) || !c.Feishu[0].Enabled {
		t.Fatalf("%+v %v", c, err)
	}
	if i := slices.IndexFunc(c.Feishu, func(t tools.FeishuTool) bool { return t.Name == "read_chat" }); c.Feishu[i].Enabled {
		t.Error("read_chat is off")
	}

	// 回归：以前按 feishu__ 前缀匹配，而飞书工具没有前缀，所以按飞书筛选永远是空的。
	exec(`insert into connectors (slug, name, url) values ('crm', 'CRM', 'http://crm.test')`)
	exec(`insert into connector_tools (connector_id, name, key, label) select id, 'find', 'crm__find', '查客户' from connectors`)
	exec(`insert into audit_logs (tool, created_at) values ('search_docs', now() - interval '3 minutes'), ('read_chat', now() - interval '2 minutes'), ('crm__find', now() - interval '1 minute'), ('bash', now())`)
	for name, tc := range map[string]struct {
		f    AuditFilter
		want []string
	}{
		"everything": {AuditFilter{}, []string{"执行命令", "CRM · 查客户", "飞书 · 读取聊天记录", "飞书 · 搜索文档"}},
		"Feishu":     {AuditFilter{Feishu: true}, []string{"飞书 · 读取聊天记录", "飞书 · 搜索文档"}},
		"one tool":   {AuditFilter{Tool: "search_docs"}, []string{"飞书 · 搜索文档"}},
		"connector":  {AuditFilter{Connector: "crm"}, []string{"CRM · 查客户"}},
	} {
		tc.f.Limit = 10
		rows, err := s.Audit(ctx, tc.f)
		if err != nil {
			t.Fatal(err)
		}
		got := []string{}
		for _, r := range rows {
			got = append(got, r["toolLabel"].(string))
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: %q", name, got)
		}
	}
}
