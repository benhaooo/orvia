package tools

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"orvia/internal/agent"
	"orvia/internal/chat"
	"orvia/internal/platform/db/dbtest"
	"orvia/internal/platform/db/query"
	"orvia/internal/platform/tooldesc"
)

func names(list []*agent.Tool) string {
	out := make([]string, len(list))
	for i, t := range list {
		out[i] = t.Name
	}
	return strings.Join(out, " ")
}

type noOutputs struct{}

func (noOutputs) ReadOutput(context.Context, string) (string, []byte, error) { return "", nil, nil }

func TestDefinitions(t *testing.T) {
	seen := map[string]bool{}
	for _, d := range slices.Concat(General, Feishu) {
		if seen[d.Name] {
			t.Errorf("%s is defined twice", d.Name)
		}
		seen[d.Name] = true
		if d.Label == "" || d.Description == "" {
			t.Errorf("%s has nothing to show the admin", d.Name)
		}
		if tool := d.tool(&Context{}, &Deps{}); (tool.Prepare != nil) != d.Confirm || (tool.Execute != nil) == d.Confirm {
			t.Errorf("%s: Confirm is %v, but the tool disagrees", d.Name, d.Confirm)
		}
		if d.Confirm && !d.Attended {
			t.Errorf("%s asks first, but scheduled runs have no one to answer", d.Name)
		}
	}
	groups := []Group{}
	for _, d := range slices.Concat(Feishu, General) {
		if d.Group == (Group{}) {
			continue
		}
		if n := len(groups); n == 0 || groups[n-1] != d.Group {
			if slices.Contains(groups, d.Group) {
				t.Errorf("%s is not next to the rest of its group", d.Name)
			}
			groups = append(groups, d.Group)
		}
	}
	for _, d := range Feishu {
		if d.Group.System == "" || len(d.Scopes) == 0 {
			t.Errorf("%s: %+v", d.Name, d)
		}
	}
}

// 摘要显示在时间线里工具名的后面，也写进审计日志。
func TestSummaries(t *testing.T) {
	for _, c := range []struct{ tool, args, want string }{
		{"search_docs", `{"query": "报销"}`, "「报销」"},
		{"search_docs", `{"query": "报销", "mine": true, "sort": "recently_edited"}`, "「报销」 · 我创建的 · 最近编辑"},
		{"search_docs", `{"query": "", "mine": false, "sort": "recently_opened"}`, "最近打开"},
		{"search_docs", `{"sort": "relevance"}`, ""},
		{"read_doc", `{"url": "https://x.feishu.cn/docx/a"}`, "https://x.feishu.cn/docx/a"},
		{"read_chat", `{"chat": "current", "hours": 24}`, "当前会话 · 24 小时"},
		{"read_chat", `{"chat": "项目群", "date": "yesterday"}`, "「项目群」 · yesterday"},
		{"send_message", `{"to": "group", "name": "项目群", "text": "开会"}`, "群「项目群」"},
		{"send_message", `{"to": "person", "name": "小王", "text": "开会"}`, "「小王」"},
		{"create_scheduled_task", `{"name": "日报"}`, "日报"},
		{SaveToFeishu, `{"paths": ["outputs/a.pptx", "outputs/b.docx"]}`, "outputs/a.pptx、outputs/b.docx"},
	} {
		var args map[string]any
		if err := json.Unmarshal([]byte(c.args), &args); err != nil {
			t.Fatal(err)
		}
		if got := Find(c.tool).Summary(args); got != c.want {
			t.Errorf("%s %s: %q, want %q", c.tool, c.args, got, c.want)
		}
	}
}

func TestBuild(t *testing.T) {
	// 智能体保存的先后不影响给模型的顺序；飞书工具和不认识的名字不在这里。
	picked := []string{"manage_scheduled_task", "search_docs", "gone", "create_scheduled_task", "current_time", "list_scheduled_tasks"}
	got := Build(picked, &Context{Kind: chat.KindWeb}, &Deps{})
	if names(got) != "current_time create_scheduled_task list_scheduled_tasks manage_scheduled_task" || got[0].Label != "当前时间" || got[1].Kind != tooldesc.KindSchedule || got[1].Summary == nil {
		t.Errorf("got %s", names(got))
	}
	if got := names(Build(picked, &Context{Kind: chat.KindScheduled}, &Deps{})); got != "current_time list_scheduled_tasks" {
		t.Errorf("scheduled run got %s", got)
	}
}

func TestBuildFeishu(t *testing.T) {
	ctx := t.Context()
	pool := dbtest.Pool(t)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	picked := []string{"current_time", "send_message", SaveToFeishu, "read_chat", "read_doc", "search_docs"}
	build := func(c *Context) ([]*agent.Tool, Guide) {
		t.Helper()
		list, guide, err := BuildFeishu(ctx, picked, c, &Deps{Pool: pool})
		if err != nil {
			t.Fatal(err)
		}
		return list, guide
	}
	group := &Context{Kind: chat.KindFeishuGroup, UserID: "甲", FeishuOpenID: "ou_1", Outputs: noOutputs{}}
	if list, guide := build(group); len(list) != 0 || guide != (Guide{}) {
		t.Fatalf("Feishu is not connected, got %s", names(list))
	}
	exec(`with a as (insert into agents (name, system_prompt, persona) values ('a', '', '{}') returning id)
 insert into feishu_app (app_id, secret, edition, agent_id) select 'cli_a', 's', 'feishu', id from a`)

	const all = "search_docs read_doc read_chat send_message save_to_feishu"
	list, guide := build(group)
	if names(list) != all || list[0].Label != "飞书 · 搜索文档" || guide != (Guide{"飞书", FeishuInstructions}) {
		t.Fatalf("got %s, %+v", names(list), guide)
	}
	// 回归：以前按提问的人过滤，群聊里换人发言，工具列表和使用说明跟着变，请求开头的缓存从头失效。
	if other, g := build(&Context{Kind: chat.KindFeishuGroup, UserID: "乙", Outputs: noOutputs{}}); names(other) != all || g != guide {
		t.Errorf("tools differ by who asks: %s", names(other))
	}
	if list, _ := build(&Context{Kind: chat.KindWeb}); names(list) != "search_docs read_doc read_chat send_message" {
		t.Errorf("without a computer: %s", names(list))
	}
	if list, _ := build(&Context{Kind: chat.KindScheduled, Outputs: noOutputs{}}); names(list) != "search_docs read_doc read_chat save_to_feishu" {
		t.Errorf("scheduled run: %s", names(list))
	}

	exec(`insert into tool_settings values ('read_chat', false, ''), ('read_doc', true, '优先读制度')`)
	exec(`update feishu_app set instructions = '先搜索'`)
	list, guide = build(group)
	if names(list) != "search_docs read_doc send_message save_to_feishu" || !strings.HasSuffix(list[1].Description, "\n\n优先读制度") || guide.Text != "先搜索" {
		t.Errorf("after the admin's changes: %s, %q, %+v", names(list), list[1].Description, guide)
	}
	// 回归：以前停用接入后，智能体仍拿到飞书工具和「先搜索」的说明，每次调用都失败。
	exec(`update feishu_app set enabled = false`)
	if list, guide := build(group); len(list) != 0 || guide != (Guide{}) {
		t.Errorf("Feishu is switched off, got %s, %+v", names(list), guide)
	}

	q := query.New(pool)
	for name, want := range map[string]bool{"read_chat": false, "read_doc": true, "list_my_chats": true, "current_time": false} {
		if on, err := FeishuToolOn(ctx, q, name); err != nil || on != want {
			t.Errorf("%s on = %v, %v", name, on, err)
		}
	}
	scopes, err := FeishuScopes(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	asked := make([]string, len(scopes))
	for i, s := range scopes {
		asked[i] = s.Scope
	}
	if !slices.Contains(asked, "docx:document:readonly") || slices.Contains(asked, "im:message:readonly") {
		t.Errorf("scopes should follow the tools that are on: %v", asked)
	}
}
