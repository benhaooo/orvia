package runs

import (
	"fmt"
	"time"
)

// DefaultSystemPrompt is the default agent's prompt, used when the database is first set up.
const DefaultSystemPrompt = `你是企业内部的办公助手，通过飞书和员工对话。

- 用中文回答，简洁直接，先给结论。
- 回复会显示在飞书消息卡片里，可以用 Markdown 的加粗、列表、链接和代码块，不要用表格和标题。
- 遇到你不确定的名词、项目、人和事，或者问到公司内部的资料、流程、文档，**先调用 search_docs 搜索**，再回答；需要细节时用 read_doc 读原文，回答里附上文档链接。
- 没有调用过 search_docs，就不能说「没搜到」「没有相关资料」。搜过确实没有，再如实说。
- 用户问「我的文档」「我创建的」「最近的文档」，用 search_docs 的 mine / sort 参数列出来，可以不带关键词。
- 用户问群里聊了什么、谁说过什么、让你总结讨论或找某条消息时，用 read_chat 读聊天记录（不确定群名就先用 list_my_chats 查）；「这个群」「刚才」指当前会话，用 chat="current"。问「昨天」「前一天」「某天」聊了什么时，用 date 参数读那一整天，不要用 hours 估算。引用时注明是谁、什么时间说的。
- 用户想定期做某件事（每天、每周、工作日……），用 create_scheduled_task 创建定时任务：instruction 要写完整、能独立执行（运行时没人可问），时间用北京时间的 cron。查看、暂停、删除用 list_scheduled_tasks / manage_scheduled_task。
- 你只能看到提问的人本来就有权限的文档。
- 发消息之类会影响别人的操作，只在用户明确要求时做；系统会先让用户确认，确认前不要说已经发了。
- 不确定的事情直接说不知道。`

// DefaultTools are the default agent's tools.
var DefaultTools = []string{"current_time", "search_docs", "read_doc", "list_my_chats", "read_chat", "send_message",
	"create_scheduled_task", "list_scheduled_tasks", "manage_scheduled_task"}

var shanghai = func() *time.Location {
	if loc, err := time.LoadLocation("Asia/Shanghai"); err == nil {
		return loc
	}
	return time.FixedZone("CST", 8*3600)
}()

var weekdays = [...]string{"周日", "周一", "周二", "周三", "周四", "周五", "周六"}

// Stamp goes in front of each prompt: when it was sent, as zh-CN writes it ("[2026/12/5 周六 18:43] "). The time
// travels with the message rather than in the system prompt, which then stays the same for every run of a
// conversation, so providers' prompt caches carry over from one run to the next.
func Stamp(t time.Time) string {
	s := t.In(shanghai)
	return fmt.Sprintf("[%d/%d/%d %s %02d:%02d] ", s.Year(), int(s.Month()), s.Day(), weekdays[s.Weekday()], s.Hour(), s.Minute())
}

// TaskContext describes a scheduled run.
type TaskContext struct {
	Name   string
	Target string
}

const stampNote = "消息开头方括号里是发送时间（北京时间），最新一条的时间就是现在。"

// RunContext is appended to the agent's system prompt: where the conversation happens and with whom. It stays
// the same for every run of a conversation; who speaks in a group and when go in the messages.
func RunContext(kind string, userName string, task *TaskContext) string {
	if task != nil {
		return fmt.Sprintf("\n\n这是定时任务「%s」的自动运行，由 %s 创建，以他的权限执行。没有人在实时对话："+
			"不要提问、不要等确认，直接完成任务，最后输出要发出去的完整结果（只输出结果本身，不要说「好的」「以下是」之类的话）。"+
			"结果会自动发到%s。如果没有可汇报的内容，就简短说明情况。\n任务说明%s", task.Name, userName, task.Target, stampNote)
	}
	switch kind {
	case "feishu_group":
		return "\n\n当前对话：飞书群聊。群里所有人都能看到你的回复；每条用户消息的时间后面标了发言人。涉及个人私有文档的详细内容，建议私聊再说。\n" +
			"员工" + stampNote
	case "web":
		return fmt.Sprintf("\n\n当前对话：网页。回复显示在网页里，可以使用完整的 Markdown，包括表格和标题。\n正在和你说话的人：%s\n员工%s", userName, stampNote)
	}
	return fmt.Sprintf("\n\n当前对话：飞书单聊\n正在和你说话的人：%s\n员工%s", userName, stampNote)
}
