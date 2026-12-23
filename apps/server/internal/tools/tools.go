package tools

import (
	"context"
	"encoding/json"
	"fmt"

	"orvia/internal/actions"
	"orvia/internal/agent"
	"orvia/internal/feishu"
	"orvia/internal/platform/db"
	"orvia/internal/tasks"
)

type Context struct {
	RunID          string
	AgentID        string
	ConversationID string
	// 会话来源类型：feishu_p2p | feishu_group | web | scheduled
	Kind         string
	UserID       string
	UserName     string
	Feishu       *Identity
	FeishuChatID string
	Confirm      actions.Presenter
}

type Identity struct {
	AppID  string
	OpenID string
}

type Deps struct {
	Pool    *db.Pool
	Feishu  *feishu.Service
	Auth    *feishu.UserAuth
	Actions *actions.Service
	Tasks   *tasks.Service
}

type Info struct {
	Name        string `json:"name"`
	Label       string `json:"label"`
	Description string `json:"description"`
	Identity    string `json:"identity"`
	SideEffect  bool   `json:"sideEffect"`
}

// Catalog 为通用内置工具目录；飞书工具属于内置工具包（feishu.Pack），由连接器统一管理并通过 BuildPack 构建。
var Catalog = []Info{
	{"current_time", "当前时间", "获取当前日期和时间", "—", false},
	{"create_scheduled_task", "创建定时任务", "按计划自动运行并把结果发到飞书，创建前需要确认", "员工本人", true},
	{"list_scheduled_tasks", "查看定时任务", "列出员工自己的定时任务", "—", false},
	{"manage_scheduled_task", "管理定时任务", "暂停、恢复、删除或立即运行自己的定时任务", "—", false},
	{Computer, "电脑", "一台临时电脑（沙箱）：执行命令、读写文件，做 PPT、Word、Excel 并交付给员工", "—", false},
	{WebSearch, "联网搜索", "用模型服务自带的搜索查公开信息，回答附出处", "—", false},
	{Visuals, "可视化表达", "在网页对话的回复里用流程图、步骤、图表、关键数字等帮助理解，需要时加上能操作的控件", "—", false},
}

// Computer 为沙箱能力总开关（对应 bash、view、create_file、str_replace、present_files 等），实际工具由 sandbox 包构建。
const Computer = "computer"

// WebSearch 打开模型服务自带的联网搜索：搜索在模型服务端执行，不是本地工具，各协议的写法见 agent 包。
const WebSearch = "web_search"

// WebSearchPrompt 在打开联网搜索时拼到 system prompt 末尾。
const WebSearchPrompt = "\n\n## 联网搜索\n\n公开信息（新闻、价格、政策、行业数据、产品资料等）优先联网搜索；公司内部的资料、流程、文档用接入系统的工具查。" +
	"分不清时先查内部，再联网补充。回答里附上出处。\n"

func Label(name string) string {
	for _, t := range Catalog {
		if t.Name == name {
			return t.Label
		}
	}
	if t := feishu.PackToolByName(name); t != nil {
		return feishu.PackName + " · " + t.Label
	}
	return name
}

// Known 判断是否为已知通用工具或工具包工具；工具包关闭时智能体上保留的对应工具名仍算合法，运行时再跳过。
func Known(name string) bool {
	for _, t := range Catalog {
		if t.Name == name {
			return true
		}
	}
	return feishu.PackToolByName(name) != nil
}

type factory func(c *Context, d *Deps) *agent.Tool

var factories = map[string]factory{
	"current_time":          currentTime,
	"create_scheduled_task": createScheduledTask,
	"list_scheduled_tasks":  listScheduledTasks,
	"manage_scheduled_task": manageScheduledTask,
}

// packFactories 实现 feishu.Pack 中的飞书工具（save_to_feishu 需操作沙箱文件，在 internal/sandbox 中实现）。
var packFactories = map[string]factory{
	"search_docs":   searchDocs,
	"read_doc":      readDoc,
	"list_my_chats": listMyChats,
	"read_chat":     readChat,
	"send_message":  sendMessage,
}

// BuildPack 构建飞书工具包中的单个工具，未在此实现的工具返回 nil；工具的启用校验、权限过滤与展示标签由 connectors 包负责。
func BuildPack(name string, c *Context, d *Deps) *agent.Tool {
	if f := packFactories[name]; f != nil {
		return f(c, d)
	}
	return nil
}

// Build 构建智能体已启用的通用工具并忽略未知名称（防止工具下线导致历史配置失效）；工具包和外部连接器工具由 connectors 包提供。
func Build(names []string, c *Context, d *Deps) []*agent.Tool {
	var out []*agent.Tool
	for _, n := range names {
		if f := factories[n]; f != nil {
			t := f(c, d)
			t.Label = Label(n)
			out = append(out, t)
		}
	}
	return out
}

func CurrentTime() *agent.Tool { return currentTime(nil, nil) }

func parse(args json.RawMessage, v any) error {
	if err := json.Unmarshal(args, v); err != nil {
		return fmt.Errorf("参数格式不正确：%w", err)
	}
	return nil
}

func run[T any](fn func(ctx context.Context, p T) (agent.Result, error)) func(context.Context, json.RawMessage) (agent.Result, error) {
	return func(ctx context.Context, args json.RawMessage) (agent.Result, error) {
		var p T
		if err := parse(args, &p); err != nil {
			return agent.Result{}, err
		}
		return fn(ctx, p)
	}
}
