package integrations

// What the "接入" page knows about each platform: what it is, which skills it brings, what it needs.

type Platform struct {
	ID          string
	Name        string
	Description string
	// Available: can be connected from the console now.
	Available bool
}

var Platforms = []Platform{
	{"feishu", "飞书", "员工在飞书里私聊或在群里 @ 机器人；智能体以员工本人的权限读文档、读群聊、发消息。", true},
	{"dingtalk", "钉钉", "在钉钉里使用同一个智能体。", false},
	{"wecom", "企业微信", "在企业微信里使用同一个智能体。", false},
}

// Scope is a permission an app or employee grants.
type Scope struct {
	Scope string `json:"scope"`
	Label string `json:"label"`
	// Required: always requested (the integration does not work without it).
	Required bool `json:"required,omitempty"`
}

// UserScopes are the user-identity scopes Orvia can request when an employee authorizes.
var UserScopes = []Scope{
	{"offline_access", "保持授权（刷新令牌），员工不用反复授权", true},
	{"search:docs:read", "搜索云文档", false},
	{"docx:document:readonly", "读取新版文档", false},
	{"wiki:wiki:readonly", "读取知识库", false},
	{"contact:user:search", "按名字找人（给同事发消息时用）", false},
	{"im:chat:readonly", "列出员工所在的群", false},
	{"im:message:readonly", "读取员工所在会话的聊天记录", false},
	{"contact:user.base:readonly", "显示聊天记录里发言人的名字", false},
	{"drive:file:upload", "把文件存到员工自己的云空间", false},
	{"drive:drive.metadata:readonly", "找到员工云空间的根目录（存文件时用）", false},
}

// AppScopes are the app-identity scopes to enable in the Feishu console (the bot itself).
var AppScopes = []Scope{
	{"im:message.p2p_msg:readonly", "读取用户发给机器人的单聊消息", true},
	{"im:message.group_at_msg:readonly", "接收群聊中 @ 机器人的消息", true},
	{"im:message:send_as_bot", "以应用的身份发消息", true},
	{"im:message:update", "更新应用发送的消息（流式回复、确认卡片）", true},
	{"im:chat:readonly", "获取机器人所在的群", true},
	{"im:message.reactions:write_only", "给消息加表情回复（回复进行中又收到的消息，会加一个表情表示会一并处理，可选）", false},
	{"im:resource", "上传、下载消息里的文件和图片（智能体收发文件时用，可选）", false},
	{"im:message:readonly", "读取被回复的消息（群里回复文件并 @ 机器人时取文件，可选）", false},
	{"contact:user.base:readonly", "获取用户姓名（可选）", false},
	{"contact:department.base:readonly", "获取部门信息（连接器按部门限制范围时用，可选）", false},
	{"contact:user.department:readonly", "获取员工所在部门（连接器按部门限制范围时用，可选）", false},
}

// SkillGroup is what connecting Feishu lets an agent do, grouped as an admin thinks about it.
type SkillGroup struct {
	ID          string
	Name        string
	Description string
	// Tools and the user-identity scopes each needs.
	Tools []SkillTool
}

type SkillTool struct {
	Name       string
	UserScopes []string
}

var Skills = []SkillGroup{
	{"docs", "云文档与知识库", "按员工本人的权限搜索和阅读文档，看不到他本来看不到的内容。", []SkillTool{
		{"search_docs", []string{"search:docs:read"}},
		{"read_doc", []string{"docx:document:readonly", "wiki:wiki:readonly"}},
	}},
	{"chats", "群聊与消息", "读取员工所在群的聊天记录、帮员工给群或同事发消息（发之前要本人确认）。", []SkillTool{
		{"list_my_chats", []string{"im:chat:readonly"}},
		{"read_chat", []string{"im:message:readonly", "contact:user.base:readonly"}},
		{"send_message", []string{"contact:user:search"}},
	}},
	{"drive", "存到云空间", "把智能体做好的文件存到员工自己的飞书云空间（需要开启「电脑」）。", []SkillTool{
		{"computer", []string{"drive:file:upload", "drive:drive.metadata:readonly"}},
	}},
	{"schedule", "定时推送", "员工在对话里设置定时任务，到点以本人的权限运行，结果由机器人推送到飞书私聊或群。", []SkillTool{
		{"create_scheduled_task", []string{}},
		{"list_scheduled_tasks", []string{}},
		{"manage_scheduled_task", []string{}},
	}},
}

// Event is an event or callback to subscribe in the Feishu console, both over the long connection.
type Event struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
	Key  string `json:"key"`
}

var Events = []Event{
	{"事件", "接收消息", "im.message.receive_v1"},
	{"回调", "卡片回传交互", "card.action.trigger"},
}
