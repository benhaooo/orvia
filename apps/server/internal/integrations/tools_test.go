package integrations

import (
	"net/http"
	"strings"
	"testing"

	"orvia/internal/feishu"
	"orvia/internal/platform/crypto"
	"orvia/internal/platform/db/dbtest"
	"orvia/internal/platform/notify"
	"orvia/internal/tools"
)

// connected 返回服务，和按名字查智能体工具的函数；库里有三个智能体，还没有接入飞书。
func connected(t *testing.T) (s *Service, agents map[string]string, toolsOf func(name string) string) {
	t.Helper()
	pool := dbtest.Pool(t)
	original := http.DefaultTransport
	http.DefaultTransport = &anyBot{}
	t.Cleanup(func() { http.DefaultTransport = original })
	if _, err := pool.Exec(t.Context(), `with a as (insert into agents (name, system_prompt, persona) values
 ('先建的', 'p', '{}'), ('回复飞书的', 'p', '{}'), ('挑过的', 'p', '{}') returning id, name)
 insert into agent_tools (agent_id, tool) select id, case name when '挑过的' then 'send_message' else 'current_time' end from a`); err != nil {
		t.Fatal(err)
	}
	agents = map[string]string{}
	rows, err := pool.Query(t.Context(), `select name, id::text from agents`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var name, id string
		if err := rows.Scan(&name, &id); err != nil {
			t.Fatal(err)
		}
		agents[name] = id
	}
	box := crypto.New("test")
	return New(pool, feishu.NewService(pool, box), box, notify.New(pool), ""), agents, func(name string) (out string) {
		t.Helper()
		if err := pool.QueryRow(t.Context(), `select string_agg(tool, ' ' order by tool) from agent_tools t join agents a on a.id = t.agent_id where a.name = $1`, name).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
}

func TestFirstConnectionGivesDefaultTools(t *testing.T) {
	s, agents, toolsOf := connected(t)
	save := func(in ConfigInput) {
		t.Helper()
		if _, err := s.Save(t.Context(), in); err != nil {
			t.Fatal(err)
		}
	}
	save(ConfigInput{AppID: "cli_a", AppSecret: "s", AgentID: agents["回复飞书的"]})
	if got := toolsOf("回复飞书的"); got != "current_time list_my_chats read_chat read_doc search_docs" {
		t.Errorf("the agent that answers in Feishu has %s", got)
	}
	// 只有第一次接入时才给：之后换智能体、换应用都不动管理员的选择。
	save(ConfigInput{AgentID: agents["先建的"]})
	save(ConfigInput{AppID: "cli_b", AppSecret: "s"})
	if got := toolsOf("先建的"); got != "current_time" {
		t.Errorf("another agent has %s", got)
	}
}

func TestFirstConnectionKeepsChosenTools(t *testing.T) {
	s, agents, toolsOf := connected(t)
	if _, err := s.Save(t.Context(), ConfigInput{AppID: "cli_a", AppSecret: "s", AgentID: agents["挑过的"]}); err != nil {
		t.Fatal(err)
	}
	if got := toolsOf("挑过的"); got != "send_message" {
		t.Errorf("got %s", got)
	}
}

func TestFeishuToolSettings(t *testing.T) {
	s, agents, _ := connected(t)
	ctx := t.Context()
	if _, err := s.SaveInstructions(ctx, "先搜索"); err == nil {
		t.Error("saved instructions before Feishu is connected")
	}
	d, err := s.Save(ctx, ConfigInput{AppID: "cli_a", AppSecret: "s", AgentID: agents["回复飞书的"]})
	if err != nil {
		t.Fatal(err)
	}
	if len(d.ToolGroups) != 3 || d.ToolGroups[0].Name != "文档" || d.Instructions != tools.FeishuInstructions {
		t.Fatalf("%+v", d.ToolGroups)
	}
	if _, err := s.pool.Exec(ctx, `insert into audit_logs (tool, label, summary, is_error) values ('read_chat', '', '', true), ('read_chat', '', '', false)`); err != nil {
		t.Fatal(err)
	}
	// 回归：以前每次都带上两项，几乎同时改时，后到的请求用旧值盖掉前一个。
	off, note := false, " 只看项目群 "
	if _, err = s.SaveTool(ctx, "read_chat", ToolInput{Enabled: &off}); err != nil {
		t.Fatal(err)
	}
	if d, err = s.SaveTool(ctx, "read_chat", ToolInput{Note: &note}); err != nil {
		t.Fatal(err)
	}
	if on, err := s.SaveTool(ctx, "read_doc", ToolInput{Note: &note}); err != nil || !on.ToolGroups[0].Tools[1].Enabled {
		t.Errorf("adding a note turned the tool off: %v", err)
	}
	chat := d.ToolGroups[1].Tools[1]
	if chat.Name != "read_chat" || chat.Enabled || chat.Note != "只看项目群" || chat.Calls != 2 || chat.Errors != 1 {
		t.Errorf("%+v", chat)
	}
	for _, scope := range d.Setup["userScopes"].([]feishu.Scope) {
		if scope.Scope == "im:message:readonly" {
			t.Error("still asks for the permission of a tool that is off")
		}
	}
	for name, note := range map[string]string{"current_time": "", "nope": "", "read_doc": strings.Repeat("字", 1001)} {
		if _, err := s.SaveTool(ctx, name, ToolInput{Note: &note}); err == nil {
			t.Errorf("saved %s", name)
		}
	}

	own := func() (out string) {
		t.Helper()
		if err := s.pool.QueryRow(ctx, `select coalesce(instructions, 'default') from feishu_app`).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	for _, c := range []struct{ text, shown, stored string }{
		{"先搜索", "先搜索", "先搜索"},
		{"", "", ""},
		{tools.FeishuInstructions + "\n", tools.FeishuInstructions, "default"},
	} {
		if d, err := s.SaveInstructions(ctx, c.text); err != nil || d.Instructions != c.shown || own() != c.stored {
			t.Errorf("%q: %v, stored %q", c.text, err, own())
		}
	}
	if _, err := s.SaveInstructions(ctx, strings.Repeat("字", 4001)); err == nil {
		t.Error("saved instructions that are too long")
	}
}
