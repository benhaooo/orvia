package timeline

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"orvia/internal/actions"
	"orvia/internal/agent"
)

// 网页用同一份用例测试（apps/web/src/features/chat/timeline.test.ts）。
func TestApply(t *testing.T) {
	raw, err := os.ReadFile("testdata/apply.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name   string
		Pushes []struct {
			Type string
			Data json.RawMessage
		}
		Items []any
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			var items []Item
			for _, p := range c.Pushes {
				push, err := Parse(p.Type, p.Data)
				if err != nil {
					t.Fatal(err)
				}
				if push.pushType() != p.Type {
					t.Fatalf("%s parsed as %s", p.Type, push.pushType())
				}
				items = Apply(items, push)
			}
			out, _ := json.Marshal(items)
			var got []any
			_ = json.Unmarshal(out, &got)
			if !reflect.DeepEqual(got, c.Items) {
				t.Fatalf("items = %s", out)
			}
		})
	}
	if _, err := Parse("tool_start", nil); err == nil {
		t.Fatal("unknown push type was accepted")
	}
}

func keys(items []Item) string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.base().Key
	}
	return strings.Join(out, " ")
}

func call(id string) *Tool { return NewTool("r", id, "look", nil, agent.ToolMeta{}) }

func TestFill(t *testing.T) {
	saved := &Assistant{Base: Base{KindAssistant, "saved", nil}, Text: "已保存", Done: true}
	failed := NewCompaction("r", "compact-1")
	card := NewConfirm("r", actions.ConfirmState{ActionID: "1"})
	for _, c := range []struct {
		name   string
		stored []Item
		pushes []Push
		want   string
	}{
		{"数据库里还没有的文字接在后面", []Item{saved}, []Push{Text{"saved", "r", "已"}, Text{"new", "r", "新"}, Text{"new", "r", "内容"}}, "saved new"},
		{
			"只在推送里有的项放回原来的位置",
			[]Item{call("a").Finished(true, "", 1), saved},
			[]Push{Put{Item: call("a")}, Put{Item: failed}, Put{Item: failed.Finished(false, "超时", 1)}, Text{"saved", "r", "已"}},
			"tool-r-a tool-r-compact-1 saved",
		},
		{"还没开始的工具不放", []Item{saved, call("a"), call("b")}, []Push{Put{Item: saved}, Put{Item: call("a")}}, "saved tool-r-a"},
		{
			"卡片在数据库里的位置靠前时，还没存库的文字仍排在最后",
			[]Item{call("a").Finished(true, "", 1), card, call("b").Finished(true, "", 1)},
			[]Push{Put{Item: call("a")}, Put{Item: call("b")}, Put{Item: card}, Text{"new", "r", "新内容"}},
			"tool-r-a confirm-1 tool-r-b new",
		},
		{"推送还没写完时，已经开始的工具照样放", []Item{call("a").Finished(true, "", 1), call("b"), card, call("c")}, nil, "tool-r-a tool-r-b confirm-1"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := Fill(c.stored, c.pushes)
			if keys(got) != c.want {
				t.Fatalf("items = %s", keys(got))
			}
			for _, it := range got {
				if a, ok := it.(*Assistant); ok && a.Key == "saved" && a.Text != "已保存" || ok && a.Key == "new" && a.Text != "新内容" {
					t.Fatalf("text = %q", a.Text)
				}
				if x, ok := it.(*Tool); ok && x.Key == failed.Key && x.Output != "超时" {
					t.Fatalf("compaction = %+v", x)
				}
			}
		})
	}
}

// 同一条消息的条目按出现在网页上的先后排列：要执行的工具等消息写完才开始，所以排在全部文字后面。
func TestNewReply(t *testing.T) {
	items := NewReply("r", agent.Message{Seq: 3, Content: agent.Content{
		{Type: "text", Text: "先"},
		{Type: "toolCall", ID: "a", Name: "look", Meta: &agent.ToolMeta{Label: "查看", Kind: "read", Summary: "报告"}},
		{Type: "thinking", Thinking: "嗯"},
		{Type: "text", Text: "查"},
		{Type: agent.BlockServerToolCall, ID: "s", Name: "web_search"},
		{Type: agent.BlockServerToolResult, ID: "s", Text: strings.Repeat("字", maxOutput+1), DurationMs: 30},
		{Type: "text"},
		{Type: agent.BlockServerToolCall, ID: "s2", Name: "web_search"},
		{Type: "text", Text: "好了"},
	}})
	if got := keys(items); got != "text-r-3-0 tool-r-s tool-r-s2 text-r-3-2 tool-r-a" {
		t.Fatal(got)
	}
	if a := items[0].(*Assistant); a.Text != "先查" || !a.Done {
		t.Fatal(a)
	}
	if s := items[1].(*Tool); !s.Done || !s.OK || s.MS != 30 || len([]rune(s.Output)) != maxOutput {
		t.Fatalf("search = %+v", s.Result)
	}
	if s := items[2].(*Tool); s.Done {
		t.Fatal("a search without a result is finished")
	}
	if a := items[4].(*Tool); a.Label != "查看" || a.ToolKind != "read" || a.Summary != "报告" || a.Done {
		t.Fatal(a)
	}
}

func TestAnchorConfirm(t *testing.T) {
	items := []Item{call("a"), call("b")}
	for _, c := range []struct{ card, call string }{{"1", "a"}, {"2", "a"}, {"3", "b"}, {"4", "没有这个调用"}} {
		items = AnchorConfirm(items, c.call, NewConfirm("r", actions.ConfirmState{ActionID: c.card}))
	}
	if got := keys(items); got != "tool-r-a confirm-1 confirm-2 tool-r-b confirm-3 confirm-4" {
		t.Fatal(got)
	}
}
