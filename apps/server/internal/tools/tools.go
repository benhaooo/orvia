// Package tools are the tools an agent can enable: what each is (for people, in the admin console) and what it does
// (for the model).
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

// Context is what a tool may need to know about the run it serves.
type Context struct {
	TenantID       string
	RunID          string
	AgentID        string
	ConversationID string
	// feishu_p2p | feishu_group | web | scheduled
	Kind     string
	UserID   string
	UserName string
	// Feishu is the requester's Feishu identity (from a Feishu chat, or a web user who signed in with Feishu).
	Feishu *Identity
	// FeishuChatID is this conversation's Feishu chat, when it is one (also when opened from the web).
	FeishuChatID string
	// Confirm is where confirmations of side effects are shown (Feishu card or web).
	Confirm actions.Presenter
}

// Identity is a Feishu account.
type Identity struct {
	AppID  string
	OpenID string
}

// Deps are the services tools use.
type Deps struct {
	Pool    *db.Pool
	Feishu  *feishu.Service
	Auth    *feishu.UserAuth
	Actions *actions.Service
	Tasks   *tasks.Service
}

// Info is what the admin console shows about a tool.
type Info struct {
	Name        string `json:"name"`
	Label       string `json:"label"`
	Description string `json:"description"`
	Identity    string `json:"identity"`
	SideEffect  bool   `json:"sideEffect"`
}

// Catalog is every tool, for the admin console (agent editor, audit log, overview).
var Catalog = []Info{
	{"current_time", "当前时间", "获取当前日期和时间", "—", false},
	{"search_docs", "搜索飞书文档", "搜索云文档和知识库，可列出「我创建的」「最近编辑的」", "员工本人", false},
	{"read_doc", "读取飞书文档", "读取新版文档和知识库页面的正文", "员工本人", false},
	{"list_my_chats", "列出我的群聊", "列出员工所在的飞书群", "员工本人", false},
	{"read_chat", "读取聊天记录", "读取员工所在群聊最近的消息；在群里提问时只能读当前这个群", "员工本人", false},
	{"send_message", "发送飞书消息", "给群或某个人发消息，发送前需要发起人确认", "机器人", true},
	{"create_scheduled_task", "创建定时任务", "按计划自动运行并把结果发到飞书，创建前需要确认", "员工本人", true},
	{"list_scheduled_tasks", "查看定时任务", "列出员工自己的定时任务", "—", false},
	{"manage_scheduled_task", "管理定时任务", "暂停、恢复、删除或立即运行自己的定时任务", "—", false},
	{Computer, "电脑", "一台临时电脑（沙箱）：执行命令、读写文件，做 PPT、Word、Excel 并交付给员工", "—", false},
}

// Computer switches on the sandbox tools (bash, view, create_file, str_replace, present_files); they are built by
// the sandbox package, not here.
const Computer = "computer"

// Label is a tool's name for people.
func Label(name string) string {
	for _, t := range Catalog {
		if t.Name == name {
			return t.Label
		}
	}
	return name
}

// Known reports whether a tool exists.
func Known(name string) bool {
	for _, t := range Catalog {
		if t.Name == name {
			return true
		}
	}
	return false
}

type factory func(c *Context, d *Deps) *agent.Tool

var factories = map[string]factory{
	"current_time":          currentTime,
	"search_docs":           searchDocs,
	"read_doc":              readDoc,
	"list_my_chats":         listMyChats,
	"read_chat":             readChat,
	"send_message":          sendMessage,
	"create_scheduled_task": createScheduledTask,
	"list_scheduled_tasks":  listScheduledTasks,
	"manage_scheduled_task": manageScheduledTask,
}

// Build makes the tools an agent has enabled. Unknown names are skipped, so removing a tool never breaks an agent.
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

// CurrentTime is the one tool that needs nothing, for the command line.
func CurrentTime() *agent.Tool { return currentTime(nil, nil) }

// JSON Schema helpers.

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

// parse reads a tool's arguments.
func parse(args json.RawMessage, v any) error {
	if err := json.Unmarshal(args, v); err != nil {
		return fmt.Errorf("参数格式不正确：%v", err)
	}
	return nil
}

// fail is an error the model reads.
func fail(format string, a ...any) error { return errors.New(fmt.Sprintf(format, a...)) }

// run wraps a typed tool body.
func run[T any](fn func(ctx context.Context, p T) (agent.Result, error)) func(context.Context, json.RawMessage) (agent.Result, error) {
	return func(ctx context.Context, args json.RawMessage) (agent.Result, error) {
		var p T
		if err := parse(args, &p); err != nil {
			return agent.Result{}, err
		}
		return fn(ctx, p)
	}
}
