package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"orvia/internal/actions"
	"orvia/internal/agent"
	"orvia/internal/feishu"
	"orvia/internal/platform/db"
	"orvia/internal/tasks"
)

type Context struct {
	TenantID       string
	RunID          string
	AgentID        string
	ConversationID string
	// feishu_p2p | feishu_group | web | scheduled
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

// Catalog is the general tools. Feishu's are a tool pack (feishu.Pack), managed with the connectors and built by
// BuildPack.
var Catalog = []Info{
	{"current_time", "当前时间", "获取当前日期和时间", "—", false},
	{"create_scheduled_task", "创建定时任务", "按计划自动运行并把结果发到飞书，创建前需要确认", "员工本人", true},
	{"list_scheduled_tasks", "查看定时任务", "列出员工自己的定时任务", "—", false},
	{"manage_scheduled_task", "管理定时任务", "暂停、恢复、删除或立即运行自己的定时任务", "—", false},
	{Computer, "电脑", "一台临时电脑（沙箱）：执行命令、读写文件，做 PPT、Word、Excel 并交付给员工", "—", false},
}

// Computer switches on the sandbox tools (bash, view, create_file, str_replace, present_files); they are built by
// the sandbox package, not here.
const Computer = "computer"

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

// Known: a general tool or a pack tool. Pack tools stay valid on an agent while the pack is off; runs skip them.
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

// packFactories implement feishu.Pack (save_to_feishu runs on the computer, in internal/sandbox).
var packFactories = map[string]factory{
	"search_docs":   searchDocs,
	"read_doc":      readDoc,
	"list_my_chats": listMyChats,
	"read_chat":     readChat,
	"send_message":  sendMessage,
}

// BuildPack makes one of the Feishu pack's tools; nil for a name it doesn't implement. The connectors package
// decides whether this person gets it (on, visible to them) and labels it.
func BuildPack(name string, c *Context, d *Deps) *agent.Tool {
	if f := packFactories[name]; f != nil {
		return f(c, d)
	}
	return nil
}

// Build makes the general tools an agent has enabled. Unknown names are skipped, so removing a tool never breaks an
// agent; pack and connector tools come from the connectors package.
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

type schema = map[string]any

func object(props schema, required ...string) schema {
	s := schema{"type": "object", "properties": props}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

func str(desc string) schema { return schema{"type": "string", "description": desc} }

func enum(desc string, values ...string) schema {
	s := schema{"type": "string", "enum": values}
	if desc != "" {
		s["description"] = desc
	}
	return s
}

func parse(args json.RawMessage, v any) error {
	if err := json.Unmarshal(args, v); err != nil {
		return fmt.Errorf("参数格式不正确：%v", err)
	}
	return nil
}

func fail(format string, a ...any) error { return errors.New(fmt.Sprintf(format, a...)) }

func run[T any](fn func(ctx context.Context, p T) (agent.Result, error)) func(context.Context, json.RawMessage) (agent.Result, error) {
	return func(ctx context.Context, args json.RawMessage) (agent.Result, error) {
		var p T
		if err := parse(args, &p); err != nil {
			return agent.Result{}, err
		}
		return fn(ctx, p)
	}
}
