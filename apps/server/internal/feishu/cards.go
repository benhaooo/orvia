package feishu

import (
	"encoding/json"
	"unicode/utf8"

	"orvia/internal/actions"
)

// 飞书交互卡片（JSON 1.0）。开启 update_multi 以便在发出后局部更新卡片内容。

// 飞书整张卡片上限为 30 KB，正文预留空间给其余字段。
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

type ReplyCardState struct {
	Text      string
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

func AuthCard(link string) string {
	return encode(card([]any{
		md("Orvia 需要用你的飞书身份查文档、读你所在群的聊天记录、找人。授权后，它只能看到**你本来就有权限**的内容，可以随时在飞书里取消授权。"),
		obj{"tag": "action", "actions": []any{obj{"tag": "button", "text": obj{"tag": "plain_text", "content": "去授权"}, "type": "primary", "url": link}}},
		note("链接 30 分钟内有效，只能由你本人使用"),
	}, "需要你的授权", "blue"))
}

func LinkAccountCard(link string) string {
	return encode(card([]any{
		md("已有账号的，点下面的按钮登录网页，在个人页面关联飞书后就能在这里提问；还没有账号的，请联系管理员开通。"),
		obj{"tag": "action", "actions": []any{obj{"tag": "button", "text": obj{"tag": "plain_text", "content": "去关联"}, "type": "primary", "url": link}}},
	}, "先关联你的账号", "blue"))
}

type ConfirmState actions.ConfirmState

var confirmStatus = map[actions.Status][2]string{
	actions.StatusPending:   {"等待确认", "orange"},
	actions.StatusConfirmed: {"已确认，正在执行…", "blue"},
	actions.StatusCancelled: {"已取消", "grey"},
	actions.StatusExpired:   {"已过期，没有执行", "grey"},
	actions.StatusDone:      {"已完成", "green"},
	actions.StatusFailed:    {"执行失败", "red"},
}

// 生成确认卡片，请发起人确认有副作用的操作；按钮点击通过 card.action.trigger 回调。
func ConfirmCardObject(s ConfirmState) obj {
	st := confirmStatus[s.Status]
	elements := []any{md(s.Body)}
	switch {
	case s.Status == actions.StatusPending:
		elements = append(elements,
			obj{"tag": "action", "actions": []any{
				obj{"tag": "button", "text": obj{"tag": "plain_text", "content": "确认"}, "type": "primary", "value": obj{"orvia": "confirm", "id": s.ActionID}},
				obj{"tag": "button", "text": obj{"tag": "plain_text", "content": "取消"}, "type": "default", "value": obj{"orvia": "cancel", "id": s.ActionID}},
			}},
			note("只有发起请求的人能确认；10 分钟内不处理会自动取消"))
	case s.Detail != "":
		elements = append(elements, note(st[0]+"："+s.Detail))
	default:
		elements = append(elements, note(st[0]))
	}
	return card(elements, s.Title+" · "+st[0], st[1])
}

func ConfirmCard(s ConfirmState) string { return encode(ConfirmCardObject(s)) }

func ConnectorAuthCard(name, link string) string {
	return encode(card([]any{
		md("智能体要用你自己的账号访问「**" + name + "**」。授权后，它只能看到和操作**你本来就有权限**的内容；可以随时在网页「我的授权」里撤销。"),
		obj{"tag": "action", "actions": []any{obj{"tag": "button", "text": obj{"tag": "plain_text", "content": "去授权"}, "type": "primary", "url": link}}},
		note("链接 30 分钟内有效，只能由你本人使用"),
	}, "授权「"+name+"」", "blue"))
}
