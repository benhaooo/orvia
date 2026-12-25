package atlas

import (
	"testing"

	"orvia/internal/admin"
	"orvia/internal/agent"
	"orvia/internal/connectors"
	"orvia/internal/platform/db/dbtest"
	"orvia/internal/sandbox"
	"orvia/internal/tools"
)

func TestResources(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := t.Context()
	exec := func(sql string) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	s := New(pool, admin.New(pool, connectors.New(pool, nil, nil, ""), nil))
	picture := func() (*Picture, map[string]Resource) {
		t.Helper()
		p, err := s.Picture(ctx, 7)
		if err != nil {
			t.Fatal(err)
		}
		byLabel := map[string]Resource{}
		for _, r := range p.Resources {
			if r.Tools == nil {
				t.Errorf("%s: tools would be null in JSON", r.Label)
			}
			byLabel[r.Label] = r
		}
		return p, byLabel
	}

	exec(`insert into agents (name, system_prompt, persona) values ('a', '', '{}')`)
	_, got := picture()
	for label, r := range got {
		if r.Connected {
			t.Errorf("%s is connected, but the agent has no abilities", label)
		}
	}
	if _, ok := got["业务系统"]; !ok {
		t.Error("nothing hints that business systems can be connected")
	}

	exec(`update agents set computer_enabled = true, web_search = true`)
	exec(`insert into feishu_app (app_id, secret, edition, agent_id) select 'cli_a', 's', 'feishu', id from agents`)
	exec(`insert into connectors (slug, name, url) values ('crm', 'CRM', 'http://crm.test')`)
	exec(`insert into connector_tools (connector_id, name, key, label, enabled) select id, x, 'crm__' || x, '查客户', x = 'find' from connectors, unnest(array['find', 'closed']) x`)
	exec(`insert into tool_settings values ('read_chat', false, '')`)
	exec(`insert into agent_tools (agent_id, tool, connector_id) select a.id, x, case when x like 'crm%' then c.id end
 from agents a, connectors c, unnest(array['search_docs', 'read_chat', 'crm__find', 'crm__closed']) x`)
	exec(`insert into audit_logs (tool, label, summary, is_error) values
 ('bash', '', '', false), ('bash', '', '', true), ('present_files', '', '', false), ('web_search', '', '', false), ('search_docs', '', '', false), ('current_time', '', '', false)`)
	p, got := picture()
	for label, want := range map[string]struct {
		connected     bool
		calls, errors int32
	}{
		// 回归：以前打开了电脑和联网搜索，这里仍显示「可接入」，也没有调用次数。
		"电脑":      {true, 3, 1},
		"联网搜索":    {true, 1, 0},
		"飞书文档":    {true, 1, 0},
		"飞书群聊与消息": {false, 0, 0},
		"定时任务":    {false, 0, 0},
		"CRM":     {true, 0, 0},
		"企业邮箱":    {false, 0, 0},
	} {
		if r, ok := got[label]; !ok || r.Connected != want.connected || r.Calls != want.calls || r.Errors != want.errors {
			t.Errorf("%s: %+v", label, r)
		}
	}
	if _, ok := got["业务系统"]; ok {
		t.Error("the placeholder stays after a system is connected")
	}
	// 关掉的 read_chat 和 crm__closed 不算；电脑和联网搜索各算一个。
	if n := p.Agents[0]["tools"]; n != 4 {
		t.Errorf("the agent has %v tools", n)
	}

	exec(`update feishu_app set enabled = false`)
	exec(`update connectors set enabled = false`)
	if _, off := picture(); off["飞书文档"].Connected || off["CRM"].Connected || !off["电脑"].Connected {
		t.Error("systems that are switched off are still connected")
	}

	// 回放和实时动态按工具名找资源，所以每个工具必须在一个资源里，而且只在一个资源里。
	// 回归：飞书以前也算一个连接器，它的工具在全景里出现两次。
	times := map[string]int{}
	for _, r := range p.Resources {
		for _, x := range r.Tools {
			times[x.Name]++
		}
	}
	want := []string{"crm__find", agent.WebSearch.Name}
	for _, d := range tools.Feishu {
		want = append(want, d.Name)
	}
	for _, x := range sandbox.Tools() {
		want = append(want, x.Name)
	}
	for _, name := range want {
		if times[name] != 1 {
			t.Errorf("%s is in %d resources", name, times[name])
		}
	}
}
