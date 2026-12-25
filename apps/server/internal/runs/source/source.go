package source

import "encoding/json"

type SourceType string

const (
	SourceWeb       SourceType = "web"
	SourceFeishu    SourceType = "feishu"
	SourceScheduled SourceType = "scheduled"
)

type AttachmentSummary struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Size int64  `json:"size"`
}

type Source struct {
	DisplayText *string             `json:"displayText,omitempty"`
	UserName    string              `json:"userName,omitempty"`
	Via         SourceType          `json:"via,omitempty"`
	Files       []AttachmentSummary `json:"files,omitempty"`
	Type        SourceType          `json:"type"`
	ChatID      string              `json:"chatId,omitempty"`
	MessageID   string              `json:"messageId,omitempty"`
	TaskID      string              `json:"taskId,omitempty"`
	Attachments []Attachment        `json:"attachments,omitempty"`
	Uploads     []string            `json:"uploads,omitempty"`
	// 发消息前员工改过的可视化内容。只给模型看，不显示在对话里。
	UI []UIState `json:"ui,omitempty"`
}

type UIState struct {
	// 改过的值，JSON 对象：变量名 → 值。
	Values json.RawMessage `json:"values"`
	// 按这些值算出来的界面内容，纯文字。
	Shown string `json:"shown,omitempty"`
}

type Attachment struct {
	// 取值：file | image
	Kind string `json:"kind"`
	Key  string `json:"key"`
	Name string `json:"name,omitempty"`
	// 当附件来自被引用的消息而非当前回复的这条消息时，记录实际携带该附件的 message_id。
	MessageID string `json:"messageId,omitempty"`
}
