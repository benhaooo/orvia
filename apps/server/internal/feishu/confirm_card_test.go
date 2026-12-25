package feishu

import (
	"strings"
	"testing"

	"orvia/internal/confirmations"
)

func TestConfirmCard(t *testing.T) {
	const pending = `"value":{"id":"c1","orvia":"confirm"}`
	send := confirmations.Item{Title: "发送消息", Body: "发给小王"}
	done, failed := send, confirmations.Item{Title: "下单", Body: "一箱", Status: confirmations.StatusFailed, Detail: "没有库存"}
	done.Status, done.Detail = confirmations.StatusDone, "已发给小王"
	for _, c := range []struct {
		name   string
		status confirmations.Status
		items  []confirmations.Item
		want   []string
		not    []string
	}{
		{"one", confirmations.StatusPending, []confirmations.Item{send}, []string{`"content":"发送消息 · 等待确认"`, `"content":"发给小王"`, `"content":"确认"`, `"content":"取消"`, pending, "10 分钟内不处理会自动取消"}, []string{"1.", "全部"}},
		{"one done", confirmations.StatusDone, []confirmations.Item{done}, []string{"发送消息 · 已完成", "已完成：已发给小王"}, []string{pending}},
		{"two", confirmations.StatusPending, []confirmations.Item{send, {Title: "下单", Body: "一箱"}}, []string{"2 项操作 · 等待确认", `**1. 发送消息**\n发给小王`, `**2. 下单**\n一箱`, "全部确认", "全部取消", pending}, nil},
		{"half done", confirmations.StatusConfirmed, []confirmations.Item{done, {Title: "下单"}}, []string{"2 项操作 · 已确认，正在执行…", "已完成：已发给小王"}, []string{pending}},
		{"one failed", confirmations.StatusFailed, []confirmations.Item{done, failed}, []string{"2 项操作 · 1 项执行失败", "已完成：已发给小王", "执行失败：没有库存"}, []string{pending}},
		{"cancelled", confirmations.StatusCancelled, []confirmations.Item{send, send}, []string{"2 项操作 · 已取消"}, []string{pending}},
	} {
		card := ConfirmCard(confirmations.Card{ID: "c1", Status: c.status, Items: c.items})
		for _, want := range c.want {
			if !strings.Contains(card, want) {
				t.Errorf("%s: no %q in %s", c.name, want, card)
			}
		}
		for _, not := range c.not {
			if strings.Contains(card, not) {
				t.Errorf("%s: %q in %s", c.name, not, card)
			}
		}
	}
}

// 飞书拒收超过 30 KB 的卡片，那样员工就没法在飞书里确认。JSON 转义会让内容变长，所以按发出去的大小算。
func TestLongConfirmCardFits(t *testing.T) {
	long := confirmations.Item{Title: "发送消息", Body: strings.Repeat("> 引用\n", 3000), Status: confirmations.StatusFailed, Detail: strings.Repeat("错", 9000)}
	for _, n := range []int{1, 2, 20} {
		c := confirmations.Card{Status: confirmations.StatusFailed}
		for range n {
			c.Items = append(c.Items, long)
		}
		card := ConfirmCard(c)
		if len(card) > maxCardBytes || strings.Count(card, "完整内容在网页的对话里") != n {
			t.Errorf("%d items: %d bytes, %d shortened", n, len(card), strings.Count(card, "完整内容在网页的对话里"))
		}
	}
	if card := ConfirmCard(confirmations.Card{Items: []confirmations.Item{{Body: strings.Repeat("字", 5000)}}}); strings.Contains(card, "内容太长") {
		t.Error("a card that fits was shortened")
	}
}
