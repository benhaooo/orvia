// Package timeline 定义会话的时间线：有哪些条目，每一项长什么样、用什么键，以及怎样推送给网页。
//
// 历史由 conversations 从数据库生成，实时由 worker 边执行边推送。两边用这里同一套构造函数，所以同一项的键和内容一样，网页刷新前后也一样。
package timeline

import (
	"encoding/json"
	"fmt"
	"slices"

	"orvia/internal/actions"
	"orvia/internal/agent"
	"orvia/internal/files"
	"orvia/internal/platform/db/query"
	"orvia/internal/platform/httpx"
	"orvia/internal/runs/source"
)

type Kind string

const (
	KindUser      Kind = "user"
	KindAssistant Kind = "assistant"
	KindTool      Kind = "tool"
	KindConfirm   Kind = "confirm"
	KindFiles     Kind = "files"
	KindNotice    Kind = "notice"
)

// Item 是时间线上的一项。推送出去后不能再修改，因为它可能正在写入数据库。
type Item interface {
	base() *Base
	// 内容是否不会再变。已完成的项不接受追加的文字，也不接受未完成的替换。
	finished() bool
}

type Base struct {
	Kind Kind   `json:"kind"`
	Key  string `json:"key"`
	// 所属的 run。没有 run 处理的员工消息为 null，例如还在等待。
	RunID *string `json:"runId"`
}

func (b *Base) base() *Base  { return b }
func (*Base) finished() bool { return false }

// index 返回这个键在列表里的位置，没有时返回 -1。从后往前找，因为正在变化的项几乎都在末尾。
func index(items []Item, key string) int {
	for i, it := range slices.Backward(items) {
		if it.base().Key == key {
			return i
		}
	}
	return -1
}

// UserStatus 只在消息没有交给 run 时有值。
type UserStatus string

const (
	UserWaiting   UserStatus = "waiting"
	UserCancelled UserStatus = "cancelled"
)

type User struct {
	Base
	Status UserStatus                 `json:"status,omitempty"`
	At     httpx.Time                 `json:"at"`
	Text   string                     `json:"text"`
	Name   string                     `json:"name"`
	UserID *string                    `json:"userId"`
	Via    source.SourceType          `json:"via"`
	Files  []source.AttachmentSummary `json:"files,omitempty"`
}

// NewUser 返回一条员工消息，m 是消息所在的 runs 行。runID 是处理它的 run，没有时为 nil。
func NewUser(m query.Run, status UserStatus, runID *string) (*User, error) {
	var src source.Source
	if err := json.Unmarshal(m.Source, &src); err != nil {
		return nil, err
	}
	u := &User{
		Base: Base{KindUser, "user-" + m.ID, runID}, Status: status, At: httpx.Time{Time: m.CreatedAt},
		Text: m.Prompt, Name: src.UserName, UserID: m.UserID, Via: src.Via, Files: src.Files,
	}
	if src.DisplayText != nil {
		u.Text = *src.DisplayText
	}
	if u.Via == "" {
		u.Via = src.Type
	}
	return u, nil
}

type Assistant struct {
	Base
	Text string `json:"text"`
	// 为 false 时文字还在写。
	Done bool `json:"done"`
}

func (a *Assistant) finished() bool { return a.Done }

// TextKey 是一段文字的键。part 是同一条模型消息里，这段文字前面有几次服务端工具调用；part 相同的文字合成一项。
func TextKey(runID string, seq, part int) string {
	return fmt.Sprintf("text-%s-%d-%d", runID, seq, part)
}

// NewReply 返回一条模型消息的条目：先是文字和服务端工具，按写出的顺序；再是要执行的工具，因为它们在消息写完后才开始。
func NewReply(runID string, m agent.Message) []Item {
	var out, calls []Item
	part := 0
	for _, b := range m.Content {
		switch b.Type {
		case "text":
			key := TextKey(runID, m.Seq, part)
			if i := index(out, key); i >= 0 {
				out[i].(*Assistant).Text += b.Text
			} else if b.Text != "" {
				out = append(out, &Assistant{Base: Base{KindAssistant, key, &runID}, Text: b.Text, Done: true})
			}
		case agent.BlockServerToolCall:
			part++
			out = append(out, newCall(runID, b))
		case agent.BlockServerToolResult:
			Finish(out, runID, b.ID, !b.IsError, b.Text, b.DurationMs)
		case "toolCall":
			calls = append(calls, newCall(runID, b))
		}
	}
	return append(out, calls...)
}

func newCall(runID string, b agent.Block) *Tool {
	var meta agent.ToolMeta
	if b.Meta != nil {
		meta = *b.Meta
	}
	return NewTool(runID, b.ID, b.Name, b.Arguments, meta)
}

type Tool struct {
	Base
	Name string `json:"name"`
	// 给员工看的名称。
	Label    string         `json:"label"`
	Args     map[string]any `json:"args,omitempty"`
	ToolKind string         `json:"toolKind,omitempty"`
	Summary  string         `json:"summary,omitempty"`
	// run 已经结束而工具还没完成，表示它被中断了，由网页判断。
	Done bool `json:"done"`
	*Result
}

type Result struct {
	OK     bool   `json:"ok"`
	Output string `json:"output"`
	MS     int64  `json:"ms"`
}

// 工具输出最多给网页这么多字。
const maxOutput = 4000

func (t *Tool) finished() bool { return t.Done }

func toolKey(runID, callID string) string { return "tool-" + runID + "-" + callID }

func NewTool(runID, callID, name string, args map[string]any, meta agent.ToolMeta) *Tool {
	return &Tool{Base: Base{KindTool, toolKey(runID, callID), &runID}, Name: name, Label: meta.Label, Args: args, ToolKind: meta.Kind, Summary: meta.Summary}
}

// CompactLabel 是「整理上下文」这一步的名称。
const CompactLabel = "整理上下文"

func NewCompaction(runID, id string) *Tool {
	return NewTool(runID, id, "compact", nil, agent.ToolMeta{Label: CompactLabel})
}

// Finished 返回填好结果的副本。
func (t Tool) Finished(ok bool, output string, ms int64) *Tool {
	if r := []rune(output); len(r) > maxOutput {
		output = string(r[:maxOutput])
	}
	t.Done, t.Result = true, &Result{ok, output, ms}
	return &t
}

// Finish 给列表里的一次工具调用填上结果。
func Finish(items []Item, runID, callID string, ok bool, output string, ms int64) {
	if i := index(items, toolKey(runID, callID)); i >= 0 {
		items[i] = items[i].(*Tool).Finished(ok, output, ms)
	}
}

type Confirm struct {
	Base
	actions.ConfirmState
}

func NewConfirm(runID string, c actions.ConfirmState) *Confirm {
	return &Confirm{Base{KindConfirm, "confirm-" + c.ActionID, &runID}, c}
}

// AnchorConfirm 把一张确认卡片放到发起它的工具后面。同一个工具的几张卡片按先后调用。
func AnchorConfirm(items []Item, callID string, c *Confirm) []Item {
	i := index(items, toolKey(*c.RunID, callID)) + 1
	if i == 0 {
		return append(items, c)
	}
	for i < len(items) && items[i].base().Kind == KindConfirm {
		i++
	}
	return slices.Insert(items, i, Item(c))
}

type Files struct {
	Base
	Files []files.File `json:"files"`
}

func NewFiles(runID string, list []files.File) *Files {
	return &Files{Base{KindFiles, "files-" + runID, &runID}, list}
}

type Level string

const (
	LevelInfo  Level = "info"
	LevelError Level = "error"
)

type Notice struct {
	Base
	Level Level  `json:"level"`
	Text  string `json:"text"`
}

// NewStopped 和 NewFailed 是 run 结束时的提示；正常完成时没有提示。
func NewStopped(runID string) *Notice { return notice(runID, LevelInfo, "已停止") }

func NewFailed(runID, text string) *Notice { return notice(runID, LevelError, text) }

func notice(runID string, level Level, text string) *Notice {
	return &Notice{Base{KindNotice, "notice-" + runID, &runID}, level, text}
}
