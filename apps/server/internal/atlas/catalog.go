package atlas

import "orvia/internal/chat"

type Entry struct {
	ID    chat.Kind `json:"id"`
	Label string    `json:"label"`
	Icon  string    `json:"icon"`
}

var Entries = []Entry{
	{chat.KindFeishuP2P, "飞书私聊", "message"},
	{chat.KindFeishuGroup, "飞书群聊", "users"},
	{chat.KindWeb, "网页", "monitor"},
	{chat.KindScheduled, "定时任务", "clock"},
}

// Resource 表示智能体可触达的资源；Tools 为空时在界面上展示为“可接入”状态。
type Resource struct {
	ID          string   `json:"id"`
	Label       string   `json:"label"`
	Description string   `json:"description"`
	Icon        string   `json:"icon"`
	Tools       []string `json:"tools"`
	Identity    string   `json:"identity,omitempty"`
}

var Resources = []Resource{
	{"feishu_docs", "飞书文档", "云文档和知识库：按关键词搜索、列出最近的文档、读取正文；把做好的文件存到云空间", "doc", []string{"search_docs", "read_doc", "save_to_feishu"}, "以员工本人的权限访问，看不到他本来看不到的文档"},
	{"feishu_im", "飞书消息", "读取员工所在群的聊天记录，替员工给群或同事发消息", "message", []string{"list_my_chats", "read_chat", "send_message"}, "读取用员工本人的权限；发消息由机器人发出，发送前需要本人确认"},
	{"scheduler", "调度中心", "按计划自动运行任务，结果留在网页，也可以发到飞书私聊或群聊", "clock", []string{"create_scheduled_task", "list_scheduled_tasks", "manage_scheduled_task"}, "任务以创建人的权限运行，创建前需要本人确认"},
	{"web_search", "网络搜索", "检索公开网页、新闻和行业资料，回答时附上来源", "globe", []string{}, ""},
	{"business", "业务系统", "连接 CRM、ERP、工单等系统，直接查询业务数据", "database", []string{}, ""},
	{"sandbox", "代码沙箱", "临时的计算环境：跑代码分析数据、生成图表、操作浏览器", "terminal", []string{}, ""},
	{"mail", "企业邮箱", "整理收件箱、起草和发送邮件", "mail", []string{}, ""},
	{"im_more", "钉钉 · 企业微信", "同一个智能体接入更多办公平台", "plug", []string{}, ""},
}
