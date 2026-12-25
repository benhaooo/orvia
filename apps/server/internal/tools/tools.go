// Package tools 提供可以单独勾选的工具：通用工具和飞书工具。每个工具只在 definitions.go 里定义一次。
package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"orvia/internal/actions"
	"orvia/internal/agent"
	"orvia/internal/chat"
	"orvia/internal/feishu"
	"orvia/internal/platform/db"
	"orvia/internal/platform/tooldesc"
	"orvia/internal/tasks"
)

type Context struct {
	RunID          string
	AgentID        string
	ConversationID string
	// 会话的入口。
	Kind     chat.Kind
	UserID   string
	UserName string
	// 提问成员在当前飞书应用下的 open_id；空表示他没有关联飞书。
	FeishuOpenID string
	FeishuChatID string
	Confirm      actions.Presenter
	// 智能体在「电脑」里做好的成品；没有「电脑」时为 nil。
	Outputs Outputs
}

// Unattended 表示没有人在对话：定时任务里不能提问，也等不到确认。
func (c *Context) Unattended() bool { return c.Kind == chat.KindScheduled }

type Outputs interface {
	// ReadOutput 读取 outputs/ 里的一个文件，返回文件名和内容。
	ReadOutput(ctx context.Context, path string) (name string, data []byte, err error)
}

type Deps struct {
	Pool    *db.Pool
	Feishu  *feishu.Service
	Auth    *feishu.UserAuth
	Actions *actions.Service
	Tasks   *tasks.Service
}

type Definition struct {
	Name  string `json:"name"`
	Label string `json:"label"`
	// 给管理员看的说明；给模型看的在 build 里。
	Description string `json:"description"`
	// 以谁的身份执行；空表示和身份无关。
	Identity string `json:"identity"`
	// 执行前请发起人确认。由代码决定，管理员不能关。
	Confirm bool `json:"confirm"`
	// 新建智能体时默认勾上；飞书工具在首次接入飞书时，也给回复飞书消息的智能体勾上。
	Default bool `json:"default"`
	// 需要有人在对话，定时任务里不提供。
	Attended bool `json:"-"`
	// 要读「电脑」里的文件，沙箱可用时才提供。
	Computer bool `json:"-"`
	// 飞书工具必填。通用工具填了才在全景里显示。
	Group Group `json:"-"`
	// 要员工授权的飞书权限。
	Scopes []feishu.Scope `json:"scopes,omitempty"`
	// 含义见 agent.Tool。
	Kind    tooldesc.Kind                    `json:"-"`
	Summary func(args map[string]any) string `json:"-"`
	// 返回的工具不用写名称和展示信息，由 tool 从定义里填。
	build func(c *Context, d *Deps) *agent.Tool
}

// Group 是一组相关的工具：接入页按它分组，全景里一组是一个资源。
type Group struct {
	// 所属的系统；通用工具为空。
	System      string `json:"-"`
	Name        string `json:"name"`
	Description string `json:"description"`
	// 全景里的图标，取值见前端 atlas/NodeView.tsx。
	Icon string `json:"-"`
}

// FullLabel 是单独出现时的名字，飞书工具带上「飞书」。
func (d *Definition) FullLabel() string {
	if d.Group.System != "" {
		return d.Group.System + " · " + d.Label
	}
	return d.Label
}

func (d *Definition) usable(names []string, c *Context) bool {
	return slices.Contains(names, d.Name) && (!d.Attended || !c.Unattended()) && (!d.Computer || c.Outputs != nil)
}

func (d *Definition) tool(c *Context, deps *Deps) *agent.Tool {
	t := d.build(c, deps)
	t.Name, t.Label, t.Kind, t.Summary = d.Name, d.FullLabel(), d.Kind, d.Summary
	return t
}

// Find 按名称查定义，不是通用工具或飞书工具时返回 nil。
func Find(name string) *Definition {
	for _, list := range [][]Definition{General, Feishu} {
		for i := range list {
			if list[i].Name == name {
				return &list[i]
			}
		}
	}
	return nil
}

// Defaults 返回一组定义里新建智能体时默认勾上的工具。
func Defaults(list []Definition) []string {
	var out []string
	for _, d := range list {
		if d.Default {
			out = append(out, d.Name)
		}
	}
	return out
}

// Guide 是一个接入的系统给模型的使用说明；没有写说明时 Text 为空。
type Guide struct{ System, Text string }

// Build 构建智能体勾选的通用工具，按定义的顺序排列，同一会话里顺序不变。
func Build(names []string, c *Context, d *Deps) []*agent.Tool {
	var out []*agent.Tool
	for i := range General {
		if def := &General[i]; def.usable(names, c) {
			out = append(out, def.tool(c, d))
		}
	}
	return out
}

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
