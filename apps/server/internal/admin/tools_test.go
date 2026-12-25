package admin

import (
	"encoding/json"
	"slices"
	"testing"

	"orvia/internal/connectors"
	"orvia/internal/platform/db/dbtest"
	"orvia/internal/tools"
)

func TestFeishuInCatalog(t *testing.T) {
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
}

func TestAudit(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := t.Context()
	s := New(pool, nil, nil)
	var connector string
	if err := pool.QueryRow(ctx, `insert into connectors (slug, name, url) values ('crm', 'CRM', 'http://crm.test') returning id`).Scan(&connector); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `insert into audit_logs (tool, label, summary, connector_id, created_at) values
 ('search_docs', '飞书 · 搜索文档', '「报销」', null, now() - interval '5 minutes'),
 ('read_chat', '飞书 · 读取聊天记录', '当前会话', null, now() - interval '4 minutes'),
 ('crm__find', 'CRM · 查客户', '', $1, now() - interval '3 minutes'),
 ('crm__find', 'CRM · 查找客户', '', $1, now() - interval '2 minutes'),
 ('web_search', '联网搜索', '天气', null, now() - interval '1 minute'),
 ('bash', '执行命令', 'ls', null, now())`, connector); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		f    AuditFilter
		want []string
	}{
		"everything": {AuditFilter{}, []string{"执行命令 ls", "联网搜索 天气", "CRM · 查找客户 ", "CRM · 查客户 ", "飞书 · 读取聊天记录 当前会话", "飞书 · 搜索文档 「报销」"}},
		// 回归：以前按 feishu__ 前缀匹配，而飞书工具没有前缀，所以按飞书筛选永远是空的。
		"Feishu": {AuditFilter{Feishu: true}, []string{"飞书 · 读取聊天记录 当前会话", "飞书 · 搜索文档 「报销」"}},
		// 回归：以前按名为 computer 的工具筛选，而执行时没有这个工具，所以永远是空的。
		"computer":   {AuditFilter{Computer: true}, []string{"执行命令 ls"}},
		"one tool":   {AuditFilter{Tool: "web_search"}, []string{"联网搜索 天气"}},
		"connector":  {AuditFilter{ConnectorID: connector}, []string{"CRM · 查找客户 ", "CRM · 查客户 "}},
		"no records": {AuditFilter{Tool: "read_doc"}, []string{}},
	} {
		tc.f.Limit = 10
		raw, err := s.Audit(ctx, tc.f)
		if err != nil {
			t.Fatal(err)
		}
		var rows []struct{ Label, Summary string }
		if err := json.Unmarshal(raw, &rows); err != nil {
			t.Fatal(err)
		}
		got := []string{}
		for _, r := range rows {
			got = append(got, r.Label+" "+r.Summary)
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: %q", name, got)
		}
	}

	o, err := s.Overview(ctx, 7)
	if err != nil {
		t.Fatal(err)
	}
	if top := o.ByTool[0]; len(o.ByTool) != 5 || top.Tool != "crm__find" || top.Label != "CRM · 查找客户" || top.Calls != 2 {
		t.Errorf("tools: %+v", o.ByTool)
	}
	var used []struct {
		Name  string
		Calls int
	}
	if err := json.Unmarshal(o.ByConnector, &used); err != nil || len(used) != 1 || used[0].Calls != 2 {
		t.Errorf("connectors: %s %v", o.ByConnector, err)
	}
}
