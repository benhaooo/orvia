// agent 包负责运行工具调用主循环：将对话与工具定义发给模型、流式接收回复、执行工具并回传结果，直到模型不再调用工具为止。
//
// 消息以 JSON 形式存储在 messages.data 中，保持与早期 TypeScript 运行时（pi）一致的结构，以兼容历史对话：
//
//	user:       { role, content: [{type:"text", text}], timestamp }
//	assistant:  { role, content: [text | thinking | toolCall], api, provider, model, usage, stopReason, errorMessage?, timestamp }
//	toolResult: { role, toolCallId, toolName, content: [{type:"text", text} | {type:"image", data, mimeType}], details?, isError, timestamp }
//
// 图片数据均为 base64 编码。
package agent

import (
	"encoding/json"
	"strings"
	"time"
)

const (
	RoleUser       = "user"
	RoleAssistant  = "assistant"
	RoleToolResult = "toolResult"
	// 对此前对话的压缩摘要：后续运行从最新一条 compaction 续接（见 LoadHistory），不会直接按原角色发给模型。
	RoleCompaction = "compaction"
)

const (
	StopDone    = "stop"
	StopLength  = "length"
	StopToolUse = "toolUse"
	StopError   = "error"
	StopAborted = "aborted"
)

type Block struct {
	// 块类型：text | thinking | toolCall | image
	Type string `json:"type"`

	Text string `json:"text,omitempty"`

	Thinking          string `json:"thinking,omitempty"`
	ThinkingSignature string `json:"thinkingSignature,omitempty"`
	Redacted          bool   `json:"redacted,omitempty"`

	ID               string         `json:"id,omitempty"`
	Name             string         `json:"name,omitempty"`
	Arguments        map[string]any `json:"arguments,omitempty"`
	ThoughtSignature string         `json:"thoughtSignature,omitempty"`

	Data     string `json:"data,omitempty"`
	MimeType string `json:"mimeType,omitempty"`
}

// 内容块列表；反序列化时若 JSON 为纯字符串，则兼容读取为单个 text 块。
type Content []Block

func (c *Content) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) == nil {
		*c = Content{{Type: "text", Text: s}}
		return nil
	}
	var blocks []Block
	if err := json.Unmarshal(b, &blocks); err != nil {
		return err
	}
	*c = blocks
	return nil
}

// 单次模型调用的用量统计；Cost 单位为美元。
type Usage struct {
	Input       int  `json:"input"`
	Output      int  `json:"output"`
	CacheRead   int  `json:"cacheRead"`
	CacheWrite  int  `json:"cacheWrite"`
	TotalTokens int  `json:"totalTokens"`
	Cost        Cost `json:"cost"`
}

type Cost struct {
	Input      float64 `json:"input"`
	Output     float64 `json:"output"`
	CacheRead  float64 `json:"cacheRead"`
	CacheWrite float64 `json:"cacheWrite"`
	Total      float64 `json:"total"`
}

type Message struct {
	Role    string  `json:"role"`
	Content Content `json:"content"`

	API          string `json:"api,omitempty"`
	Provider     string `json:"provider,omitempty"`
	Model        string `json:"model,omitempty"`
	Usage        *Usage `json:"usage,omitempty"`
	StopReason   string `json:"stopReason,omitempty"`
	ErrorMessage string `json:"errorMessage,omitempty"`

	ToolCallID string `json:"toolCallId,omitempty"`
	ToolName   string `json:"toolName,omitempty"`
	Details    any    `json:"details,omitempty"`
	IsError    bool   `json:"isError,omitempty"`

	// 仅用于 compaction 消息：摘要之后第一条保留消息的 seq；若未保留任何消息则为 0。
	KeepFrom int `json:"keepFrom,omitempty"`

	Timestamp int64 `json:"timestamp"`

	// 消息在对话中的顺序号（对应数据库 messages.seq），不序列化进 JSON data 字段。
	Seq int `json:"-"`
	// 标记首块被注入了压缩摘要的消息，值为对应 compaction 消息的 seq，仅运行时使用。
	Compacted int `json:"-"`
}

func (m *Message) Text() string {
	var b strings.Builder
	for _, c := range m.Content {
		if c.Type == "text" {
			b.WriteString(c.Text)
		}
	}
	return b.String()
}

func (m *Message) ToolCalls() []Block {
	var out []Block
	for _, c := range m.Content {
		if c.Type == "toolCall" {
			out = append(out, c)
		}
	}
	return out
}

func (m *Message) Images() []Block {
	var out []Block
	for _, c := range m.Content {
		if c.Type == "image" && c.Data != "" {
			out = append(out, c)
		}
	}
	return out
}

func (m *Message) ResultText() string {
	parts := make([]string, 0, len(m.Content))
	for _, c := range m.Content {
		if c.Type == "text" {
			parts = append(parts, c.Text)
		}
	}
	return strings.Join(parts, "\n")
}

// 返回用于落库保存的消息副本。图片会原样保留，以便下次运行发送完全一致的内容、延续提供商缓存（仅在图片过多或压缩时才移除，见 trimImages）。
// 若该保留消息头部临时拼入了压缩摘要，落库时会剔除该摘要块。
func (m Message) Stored() Message {
	if m.Compacted != 0 && len(m.Content) > 0 {
		m.Content = m.Content[1:]
		m.Compacted = 0
	}
	return m
}

// 为不支持视觉的模型剥离图片二进制数据，仅保留图片占位信息使其知道曾有图片存在。
func WithoutImages(msgs []Message) []Message {
	out := make([]Message, len(msgs))
	for i, m := range msgs {
		if len(m.Images()) > 0 {
			content := make(Content, len(m.Content))
			for k, c := range m.Content {
				if c.Type == "image" {
					c.Data = ""
				}
				content[k] = c
			}
			m.Content = content
		}
		out[i] = m
	}
	return out
}

func now() int64 { return time.Now().UnixMilli() }

func UserMessage(text string) Message {
	return Message{Role: RoleUser, Content: Content{{Type: "text", Text: text}}, Timestamp: now()}
}
