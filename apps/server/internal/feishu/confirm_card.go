package feishu

import (
	"fmt"

	"orvia/internal/confirmations"
)

// 飞书整张卡片上限为 30 KB，留一点余量。
const maxCardBytes = 28 << 10

// 状态的名称，和标题栏的颜色。
var confirmStatus = map[confirmations.Status][2]string{
	confirmations.StatusPending:   {"等待确认", "orange"},
	confirmations.StatusConfirmed: {"已确认，正在执行…", "blue"},
	confirmations.StatusCancelled: {"已取消", "grey"},
	confirmations.StatusExpired:   {"已过期，没有执行", "grey"},
	confirmations.StatusDone:      {"已完成", "green"},
	confirmations.StatusFailed:    {"执行失败", "red"},
}

// ConfirmCardObject 是请发起人确认的卡片，按钮点击通过 card.action.trigger 回调。
// 内容太长时，每一项都截短，直到整张卡片不超过上限。
func ConfirmCardObject(c confirmations.Card) any {
	for limit := maxCardText; ; limit /= 2 {
		out := confirmCard(c, limit)
		if len(encode(out)) <= maxCardBytes || limit == 0 {
			return out
		}
	}
}

func ConfirmCard(c confirmations.Card) string { return encode(ConfirmCardObject(c)) }

// confirmCard 里每一项的内容和结果各最多 limit 个字。只有一项时，标题和结果就是它的。
func confirmCard(c confirmations.Card, limit int) obj {
	st := confirmStatus[c.Status]
	title, status, yes, no := c.Items[0].Title, st[0], "确认", "取消"
	many := len(c.Items) > 1
	if many {
		title, yes, no = fmt.Sprintf("%d 项操作", len(c.Items)), "全部确认", "全部取消"
		if c.Status == confirmations.StatusFailed {
			status = fmt.Sprintf("%d 项执行失败", c.Failed())
		}
	}
	var elements []any
	for i, it := range c.Items {
		body := cut(it.Body, limit, "\n\n……（内容太长，完整内容在网页的对话里）")
		if many {
			body = fmt.Sprintf("**%d. %s**\n%s", i+1, it.Title, body)
			if i > 0 {
				elements = append(elements, obj{"tag": "hr"})
			}
		}
		elements = append(elements, md(body))
		if it.Status != "" {
			result := confirmStatus[it.Status][0]
			if it.Detail != "" {
				result += "：" + cut(it.Detail, limit, "……")
			}
			elements = append(elements, note(result))
		}
	}
	switch c.Status {
	case confirmations.StatusPending:
		button := func(label, style, action string) obj {
			return obj{"tag": "button", "text": obj{"tag": "plain_text", "content": label}, "type": style, "value": obj{"orvia": action, "id": c.ID}}
		}
		elements = append(elements,
			obj{"tag": "action", "actions": []any{button(yes, "primary", "confirm"), button(no, "default", "cancel")}},
			note("只有发起请求的人能确认；10 分钟内不处理会自动取消"))
	case confirmations.StatusConfirmed, confirmations.StatusCancelled, confirmations.StatusExpired:
		elements = append(elements, note(st[0]))
	case confirmations.StatusDone, confirmations.StatusFailed:
		// 每一项后面已经写了结果。
	}
	return card(elements, title+" · "+status, st[1])
}
