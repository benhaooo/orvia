package atlas

import (
	"testing"

	"orvia/internal/connectors"
	"orvia/internal/platform/db/dbtest"
	"orvia/internal/tools"
)

// 回归：飞书以前也算一个连接器，它的工具在全景里出现两次。
func TestFeishuAppearsOnce(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := t.Context()
	for _, sql := range []string{
		`insert into agents (name, system_prompt, persona, tools) values ('a', '', '{}', '["search_docs", "crm__find"]')`,
		`insert into feishu_app (app_id, secret, edition, agent_id) select 'cli_a', 's', 'feishu', id from agents`,
		`insert into connectors (slug, name, url) values ('crm', 'CRM', 'http://crm.test')`,
		`insert into connector_tools (connector_id, name, key, label, enabled) select id, 'find', 'crm__find', '查客户', true from connectors`,
	} {
		if _, err := pool.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	p, err := New(pool, connectors.New(pool, nil, nil, "")).Picture(ctx, 7)
	if err != nil {
		t.Fatal(err)
	}
	times := map[string]int{}
	for _, r := range p.Resources {
		for _, name := range r["tools"].([]string) {
			times[name]++
		}
	}
	for _, d := range tools.Feishu {
		if times[d.Name] != 1 {
			t.Errorf("%s appears %d times", d.Name, times[d.Name])
		}
	}
	if times["crm__find"] != 1 || p.ToolLabels["search_docs"] != "飞书 · 搜索文档" {
		t.Errorf("%v %v", times, p.ToolLabels)
	}
}
