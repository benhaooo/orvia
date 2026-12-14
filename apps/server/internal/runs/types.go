package runs

type Status string

const (
	StatusQueued    Status = "queued"
	StatusRunning   Status = "running"
	StatusSucceeded Status = "succeeded"
	StatusFailed    Status = "failed"
	StatusAborted   Status = "aborted"
	StatusMerged    Status = "merged"
)

type SourceType string

const (
	SourceWeb       SourceType = "web"
	SourceFeishu    SourceType = "feishu"
	SourceScheduled SourceType = "scheduled"
)

type Source struct {
	Type        SourceType   `json:"type"`
	AppID       string       `json:"appId,omitempty"`
	ChatID      string       `json:"chatId,omitempty"`
	MessageID   string       `json:"messageId,omitempty"`
	TaskID      string       `json:"taskId,omitempty"`
	Attachments []Attachment `json:"attachments,omitempty"`
	Uploads     []string     `json:"uploads,omitempty"`
}

type Attachment struct {
	// 取值：file | image
	Kind string `json:"kind"`
	Key  string `json:"key"`
	Name string `json:"name,omitempty"`
	// 当附件来自被引用的消息而非当前回复的这条消息时，记录实际携带该附件的 message_id。
	MessageID string `json:"messageId,omitempty"`
}
