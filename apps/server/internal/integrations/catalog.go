package integrations

type Platform struct {
	ID          string
	Name        string
	Description string
	Available   bool
}

var Platforms = []Platform{
	{"feishu", "飞书", "员工在飞书里私聊或在群里 @ 机器人；智能体以员工本人的权限读文档、读群聊、发消息。", true},
	{"dingtalk", "钉钉", "在钉钉里使用同一个智能体。", false},
	{"wecom", "企业微信", "在企业微信里使用同一个智能体。", false},
}

type Scope struct {
	Scope    string `json:"scope"`
	Label    string `json:"label"`
	Required bool   `json:"required,omitempty"`
}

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

// SkillGroups group the Feishu pack's tools for the integration page (the tools themselves are feishu.Pack).
type SkillGroup struct {
	ID          string
	Name        string
	Description string
	Tools       []string
}

var Skills = []SkillGroup{
	{"docs", "云文档与知识库", "按员工本人的权限搜索和阅读文档，看不到他本来看不到的内容。", []string{"search_docs", "read_doc"}},
	{"chats", "群聊与消息", "读取员工所在群的聊天记录、帮员工给群或同事发消息（发之前要本人确认）。", []string{"list_my_chats", "read_chat", "send_message"}},
	{"drive", "存到云空间", "把智能体做好的文件存到员工自己的飞书云空间（需要开启「电脑」）。", []string{"save_to_feishu"}},
}

type Event struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
	Key  string `json:"key"`
}

var Events = []Event{
	{"事件", "接收消息", "im.message.receive_v1"},
	{"回调", "卡片回传交互", "card.action.trigger"},
}
