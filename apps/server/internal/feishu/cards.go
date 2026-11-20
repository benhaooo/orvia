package feishu

import (
	"encoding/json"
	"unicode/utf8"
)

// Interactive cards, JSON 1.0. update_multi lets us patch a card after sending it.

// maxCardText: Feishu caps the whole card at 30 KB; leave room for the rest.
const maxCardText = 12_000

type obj = map[string]any

func card(elements []any, title, template string) obj {
	c := obj{"config": obj{"wide_screen_mode": true, "update_multi": true}, "elements": elements}
	if title != "" {
		c["header"] = obj{"template": template, "title": obj{"tag": "plain_text", "content": title}}
	}
	return c
}

func md(content string) obj {
	if content == "" {
		content = " "
	}
	return obj{"tag": "markdown", "content": content}
}

func note(content string) obj {
	return obj{"tag": "note", "elements": []any{obj{"tag": "plain_text", "content": content}}}
}

func encode(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func truncate(s string) string {
	if utf8.RuneCountInString(s) <= maxCardText {
		return s
	}
	r := []rune(s)
	return string(r[:maxCardText]) + "\n\n……（内容太长，已截断）"
}

// ReplyCardState is the agent's reply, patched while it streams in.
type ReplyCardState struct {
	Text string
	// Note is the small grey line under the text: progress while running, a footnote when done.
	Note      string
	Streaming bool
	Error     bool
}

func ReplyCard(s ReplyCardState) string {
	text := truncate(s.Text)
	if s.Streaming {
		if text != "" {
			text += " ▍"
		} else {
			text = "思考中…"
		}
	}
	elements := []any{md(text)}
	if s.Note != "" {
		elements = append(elements, note(s.Note))
	}
	if s.Error {
		return encode(card(elements, "出错了", "red"))
	}
	return encode(card(elements, "", ""))
}

// TaskResultCard is a scheduled task's result, delivered to a person or a group.
func TaskResultCard(name, text, footer string, failed bool) string {
	text = truncate(text)
	if text == "" {
		text = "（没有内容）"
	}
	title, template := "定时任务 · "+name, "indigo"
	if failed {
		title, template = "定时任务失败 · "+name, "red"
	}
	return encode(card([]any{md(text), note(footer)}, title, template))
}

// AuthCard is sent privately: it asks the employee to let the bot use their Feishu permissions.
func AuthCard(link string) string {
	return encode(card([]any{
		md("Orvia 需要用你的飞书身份查文档、读你所在群的聊天记录、找人。授权后，它只能看到**你本来就有权限**的内容，可以随时在飞书里取消授权。"),
		obj{"tag": "action", "actions": []any{obj{"tag": "button", "text": obj{"tag": "plain_text", "content": "去授权"}, "type": "primary", "url": link}}},
		note("链接 30 分钟内有效，只能由你本人使用"),
	}, "需要你的授权", "blue"))
}

// ConfirmState is a confirmation request as cards and the web show it.
type ConfirmState struct {
	ActionID string `json:"actionId"`
	Title    string `json:"title"`
	// Body is Markdown describing exactly what will happen.
	Body string `json:"body"`
	// pending | confirmed | cancelled | expired | done | failed
	Status string `json:"status"`
	// Detail is the result or error after the action ran.
	Detail string `json:"detail,omitempty"`
}

var confirmStatus = map[string][2]string{
	"pending":   {"等待确认", "orange"},
	"confirmed": {"已确认，正在执行…", "blue"},
	"cancelled": {"已取消", "grey"},
	"expired":   {"已过期，没有执行", "grey"},
	"done":      {"已完成", "green"},
	"failed":    {"执行失败", "red"},
}

// ConfirmCardObject asks the requester to confirm a side effect; buttons report back through card.action.trigger.
func ConfirmCardObject(s ConfirmState) obj {
	st := confirmStatus[s.Status]
	elements := []any{md(s.Body)}
	if s.Status == "pending" {
		elements = append(elements,
			obj{"tag": "action", "actions": []any{
				obj{"tag": "button", "text": obj{"tag": "plain_text", "content": "确认"}, "type": "primary", "value": obj{"orvia": "confirm", "id": s.ActionID}},
				obj{"tag": "button", "text": obj{"tag": "plain_text", "content": "取消"}, "type": "default", "value": obj{"orvia": "cancel", "id": s.ActionID}},
			}},
			note("只有发起请求的人能确认；10 分钟内不处理会自动取消"))
	} else if s.Detail != "" {
		elements = append(elements, note(st[0]+"："+s.Detail))
	} else {
		elements = append(elements, note(st[0]))
	}
	return card(elements, s.Title+" · "+st[0], st[1])
}

func ConfirmCard(s ConfirmState) string { return encode(ConfirmCardObject(s)) }
