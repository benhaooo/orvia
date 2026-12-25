package feishu

import (
	"encoding/json"
	"unicode/utf8"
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
	return cut(s, maxCardText, "\n\n……（内容太长，已截断）")
}

// cut 最多留 limit 个字，超过时在后面写上 note。
func cut(s string, limit int, note string) string {
	if utf8.RuneCountInString(s) <= limit {
		return s
	}
	return string([]rune(s)[:limit]) + note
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

// AuthLink 是一个系统的授权入口。
type AuthLink struct {
	// 系统的标识，取值见 AuthTarget。
	Target string
	System string
	// 授权后能做什么、在哪里撤销，Markdown。
	About string
	URL   string
}

// AuthCard 请员工授权几个系统，每个系统一个按钮。
func AuthCard(links []AuthLink) string {
	var elements []any
	for _, l := range links {
		label := "去授权"
		if len(links) > 1 {
			label += "「" + l.System + "」"
		}
		elements = append(elements, md(l.About),
			obj{"tag": "action", "actions": []any{obj{"tag": "button", "text": obj{"tag": "plain_text", "content": label}, "type": "primary", "url": l.URL}}})
	}
	return encode(card(append(elements, note("链接 30 分钟内有效，只能由你本人使用")), "需要你的授权", "blue"))
}

func LinkAccountCard(link string) string {
	return encode(card([]any{
		md("已有账号的，点下面的按钮登录网页，在个人页面关联飞书后就能在这里提问；还没有账号的，请联系管理员开通。"),
		obj{"tag": "action", "actions": []any{obj{"tag": "button", "text": obj{"tag": "plain_text", "content": "去关联"}, "type": "primary", "url": link}}},
	}, "先关联你的账号", "blue"))
}
