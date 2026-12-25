package tools

import (
	"orvia/internal/feishu"
	"orvia/internal/platform/tooldesc"
)

// SaveToFeishu 的开关也决定员工能不能在网页上把文件存到自己的云空间。
const SaveToFeishu = "save_to_feishu"

const self, bot = "员工本人", "机器人"

const feishuName = "飞书"

var (
	docs      = Group{feishuName, "文档", "按员工本人的权限搜索和阅读文档，看不到他本来看不到的内容。", "doc"}
	chats     = Group{feishuName, "群聊与消息", "读取员工所在群的聊天记录、帮员工给群或同事发消息（发之前要本人确认）。", "message"}
	drive     = Group{feishuName, "云空间", "把智能体做好的文件存到员工自己的飞书云空间（需要开启「电脑」）。", "folder"}
	scheduler = Group{"", "定时任务", "按计划自动运行任务，结果留在网页，也可以发到飞书。以创建人的权限运行，创建前要本人确认。", "clock"}
)

// General 是通用工具，不需要接入别的系统。
var General = []Definition{
	{Name: "current_time", Label: "当前时间", Description: "获取当前日期和时间", Default: true, Kind: tooldesc.KindSchedule, build: currentTime},
	{
		Name: "create_scheduled_task", Label: "创建定时任务", Description: "按计划自动运行，结果留在网页，也可以发到飞书，创建前需要确认",
		Identity: self, Confirm: true, Attended: true, Default: true, Group: scheduler,
		Kind: tooldesc.KindSchedule, Summary: tooldesc.Arg("name"), build: createScheduledTask,
	},
	{
		Name: "list_scheduled_tasks", Label: "查看定时任务", Description: "列出员工自己的定时任务",
		Default: true, Group: scheduler, Kind: tooldesc.KindSchedule, build: listScheduledTasks,
	},
	{
		Name: "manage_scheduled_task", Label: "管理定时任务", Description: "暂停、恢复、删除或立即运行自己的定时任务",
		Attended: true, Default: true, Group: scheduler, Kind: tooldesc.KindSchedule, build: manageScheduledTask,
	},
}

// Feishu 是飞书工具，接入飞书后才能用。同一分组的排在一起，接入页按这个顺序展示。
var Feishu = []Definition{
	{
		Name: "search_docs", Label: "搜索文档", Description: "搜索云文档和知识库，可列出「我创建的」「最近编辑的」",
		Identity: self, Default: true, Group: docs, Kind: tooldesc.KindSearch, Summary: searchSummary,
		Scopes: []feishu.Scope{{Scope: "search:docs:read", Label: "搜索云文档"}}, build: searchDocs,
	},
	{
		Name: "read_doc", Label: "读取文档", Description: "读取新版文档和知识库页面的正文",
		Identity: self, Default: true, Group: docs, Kind: tooldesc.KindRead, Summary: tooldesc.Arg("url"),
		Scopes: []feishu.Scope{{Scope: "docx:document:readonly", Label: "读取新版文档"}, {Scope: "wiki:wiki:readonly", Label: "读取知识库"}}, build: readDoc,
	},
	{
		Name: "list_my_chats", Label: "列出我的群聊", Description: "列出员工所在的飞书群",
		Identity: self, Default: true, Group: chats, Kind: tooldesc.KindSearch,
		Scopes: []feishu.Scope{{Scope: "im:chat:readonly", Label: "列出员工所在的群"}}, build: listMyChats,
	},
	{
		Name: "read_chat", Label: "读取聊天记录", Description: "读取员工所在群聊最近的消息；在群里提问时只能读当前这个群",
		Identity: self, Default: true, Group: chats, Kind: tooldesc.KindRead, Summary: readChatSummary,
		Scopes: []feishu.Scope{
			{Scope: "im:message:readonly", Label: "读取员工所在会话的聊天记录"},
			{Scope: "contact:user.base:readonly", Label: "显示聊天记录里发言人的名字"},
		}, build: readChat,
	},
	{
		Name: "send_message", Label: "发送消息", Description: "以机器人的名义给群或某个人发消息，发送前要发起人确认",
		Identity: bot, Confirm: true, Attended: true, Group: chats, Kind: tooldesc.KindSend, Summary: sendMessageSummary,
		Scopes: []feishu.Scope{{Scope: "contact:user:search", Label: "按名字找人（给同事发消息时用）"}}, build: sendMessage,
	},
	{
		Name: SaveToFeishu, Label: "存到云空间", Description: "把智能体在电脑上做好的文件存到员工自己的云空间（需要开启「电脑」）",
		Identity: self, Computer: true, Group: drive, Kind: tooldesc.KindDeliver, Summary: tooldesc.Arg("paths"),
		Scopes: []feishu.Scope{
			{Scope: "drive:file:upload", Label: "把文件存到员工自己的云空间"},
			{Scope: "drive:drive.metadata:readonly", Label: "找到员工云空间的根目录（存文件时用）"},
		}, build: saveToFeishu,
	},
}

// FeishuInstructions 是给模型的飞书工具使用说明的默认内容，管理员可以在接入页改。
const FeishuInstructions = `- 遇到你不确定的名词、项目、人和事，或者问到公司内部的资料、流程、文档，**先调用 search_docs 搜索**，再回答；需要细节时用 read_doc 读原文，回答里附上文档链接。
- 没有调用过 search_docs，就不能说「没搜到」「没有相关资料」。搜过确实没有，再如实说。
- 用户问「我的文档」「我创建的」「最近的文档」，用 search_docs 的 mine / sort 参数列出来，可以不带关键词。
- 用户问群里聊了什么、谁说过什么、让你总结讨论或找某条消息时，用 read_chat 读聊天记录（不确定群名就先用 list_my_chats 查）；「这个群」「刚才」指当前会话，用 chat="current"。问「昨天」「前一天」「某天」聊了什么时，用 date 参数读那一整天，不要用 hours 估算。引用时注明是谁、什么时间说的。
- 你只能看到提问的人本来就有权限的文档。`
