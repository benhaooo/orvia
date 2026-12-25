// Package chat 定义会话、员工消息和 run 的取值与结构。引用它的包互相依赖，所以单独放，不引用其他业务包。
package chat

import (
	"encoding/json"
	"strings"
)

// Kind 是会话的入口，对应 conversations.kind。
type Kind string

const (
	KindWeb         Kind = "web"
	KindFeishuP2P   Kind = "feishu_p2p"
	KindFeishuGroup Kind = "feishu_group"
	KindScheduled   Kind = "scheduled"
)

// Via 是一条员工消息从哪里发来，对应 user_messages.via。飞书会话里也有从网页发来的消息，所以和入口分开记。
type Via string

const (
	ViaWeb      Via = "web"
	ViaFeishu   Via = "feishu"
	ViaSchedule Via = "schedule"
	// ViaAuthorization 是员工授权之后，系统替他说的「请继续」。
	ViaAuthorization Via = "authorization"
)

// MessageStatus 对应 user_messages.status。
type MessageStatus string

const (
	// MessagePending 表示在等待处理。
	MessagePending MessageStatus = "pending"
	// MessageAccepted 表示已经交给一个 run。
	MessageAccepted MessageStatus = "accepted"
	// MessageCancelled 表示处理之前，员工点了停止。
	MessageCancelled MessageStatus = "cancelled"
	// MessageUnsupported 是看不懂的飞书消息，只用来去重，不处理也不显示。
	MessageUnsupported MessageStatus = "unsupported"
)

// RunStatus 对应 runs.status。
type RunStatus string

const (
	RunRunning   RunStatus = "running"
	RunSucceeded RunStatus = "succeeded"
	RunFailed    RunStatus = "failed"
	RunAborted   RunStatus = "aborted"
)

// Attachment 是员工消息的一个附件，对应 user_messages.attachments 里的一项。
type Attachment struct {
	// 文件库里的 ID。飞书附件下载之前没有，没开「电脑」时不下载。
	FileID string `json:"fileId,omitempty"`
	Name   string `json:"name"`
	Size   int64  `json:"size,omitempty"`
}

// UIState 是员工在一个图形的控件上改过的值，对应 user_messages.ui 里的一项。只给模型看，不显示在对话里。
type UIState struct {
	// 改过的值，JSON 对象：变量名 → 值。
	Values json.RawMessage `json:"values"`
	// 按这些值算出来的界面内容，纯文字。
	Shown string `json:"shown,omitempty"`
}

// Names 把附件的名字连成一句。
func Names(list []Attachment) string {
	names := make([]string, len(list))
	for i, a := range list {
		names[i] = a.Name
	}
	return strings.Join(names, "、")
}
