package admin

import (
	"strings"
	"testing"

	"orvia/internal/connectors"
	"orvia/internal/platform/db/dbtest"
)

func TestAgentTools(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := t.Context()
	exec := func(sql string) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	exec(`insert into connectors (slug, name, url) values ('crm', 'CRM', 'http://crm.test'), ('erp', 'ERP', 'http://erp.test')`)
	exec(`insert into connector_tools (connector_id, name, key, label, enabled) select id, 'find', slug || '__find', '查', true from connectors`)
	cs := connectors.New(pool, nil, nil, "")
	s := New(pool, cs, nil)
	name, prompt, on, off := "a", "p", true, false
	input := func(names ...string) AgentInput { return AgentInput{Tools: &names} }

	in := input("erp__find", "current_time", "crm__find", "search_docs", "crm__find")
	in.Name, in.SystemPrompt, in.ComputerEnabled, in.WebSearch = &name, &prompt, &on, &on
	a, err := s.CreateAgent(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	const all = "crm__find current_time erp__find search_docs"
	if got := strings.Join(a.Tools, " "); got != all || !a.ComputerEnabled || !a.WebSearch || a.Visuals {
		t.Fatalf("created with %s: %+v", got, a.Agent)
	}
	check := func(what, want string) {
		t.Helper()
		list, err := s.Agents(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(list[0].Tools, " "); got != want {
			t.Errorf("%s: %s, want %s", what, got, want)
		}
	}

	// 只改一项时，其他的不变。
	if a, err = s.UpdateAgent(ctx, a.ID, AgentInput{WebSearch: &off, Visuals: &on}); err != nil || !a.ComputerEnabled || a.WebSearch || !a.Visuals {
		t.Fatalf("%+v %v", a, err)
	}
	check("after changing abilities", all)

	// 回归：以前网页保存前去掉关着的工具，管理员重新打开后，智能体已经没有它了。
	exec(`update connector_tools set enabled = false where key = 'crm__find'`)
	exec(`update connector_tools set removed_at = now() where key = 'erp__find'`)
	if _, err := s.UpdateAgent(ctx, a.ID, input(a.Tools...)); err != nil {
		t.Fatal(err)
	}
	check("saved while tools are off", all)

	// 保存失败时什么都不改。
	in = input("current_time", "gone__find")
	in.Visuals = &off
	if _, err := s.UpdateAgent(ctx, a.ID, in); err == nil {
		t.Error("saved a tool that does not exist")
	}
	check("after a rejected save", all)
	if list, _ := s.Agents(ctx); !list[0].Visuals {
		t.Error("a rejected save changed the agent")
	}

	// 删除连接器时去掉它的工具，审计日志留着。
	exec(`insert into audit_logs (tool, label, summary, connector_id) select 'crm__find', 'CRM · 查', '', id from connectors where slug = 'crm'`)
	var crm string
	if err := pool.QueryRow(ctx, `select id from connectors where slug = 'crm'`).Scan(&crm); err != nil {
		t.Fatal(err)
	}
	if d, err := cs.Detail(ctx, crm); err != nil || len(d.Usage.Agents) != 1 || d.Usage.Agents[0].Tools != 1 || d.Usage.Calls != 1 {
		t.Errorf("connector usage: %+v %v", d, err)
	}
	if err := cs.Delete(ctx, crm); err != nil {
		t.Fatal(err)
	}
	check("after deleting a connector", "current_time erp__find search_docs")
	var label string
	if err := pool.QueryRow(ctx, `select label from audit_logs where connector_id is null`).Scan(&label); err != nil || label != "CRM · 查" {
		t.Errorf("audit of a deleted connector: %q %v", label, err)
	}
	if cs.Delete(ctx, crm) == nil {
		t.Error("deleted a connector twice")
	}

	if a, err = s.UpdateAgent(ctx, a.ID, input()); err != nil || len(a.Tools) != 0 {
		t.Errorf("could not clear the tools: %+v %v", a, err)
	}
}
