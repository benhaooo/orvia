// Package agent runs the tool loop: send the conversation and tool definitions to a model, stream its answer, run
// the tools it calls, hand back the results, until it stops calling tools.
//
// Messages are stored as JSON in messages.data, in the shape the earlier TypeScript runtime (pi) wrote, so old
// conversations continue unchanged:
//
//	user:       { role, content: [{type:"text", text}], timestamp }
//	assistant:  { role, content: [text | thinking | toolCall], api, provider, model, usage, stopReason, errorMessage?, timestamp }
//	toolResult: { role, toolCallId, toolName, content: [{type:"text", text} | {type:"image", data, mimeType}], details?, isError, timestamp }
//
// Image data is base64.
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
	// RoleCompaction is a summary of the conversation before it: runs continue from the latest one (see
	// LoadHistory). It is never sent to a model as it is.
	RoleCompaction = "compaction"
)

// Stop reasons of an assistant message.
const (
	StopDone    = "stop"
	StopLength  = "length"
	StopToolUse = "toolUse"
	StopError   = "error"
	StopAborted = "aborted"
)

// Block is one piece of a message's content.
type Block struct {
	// text | thinking | toolCall | image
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

// Content is a list of blocks; a plain string is read as one text block.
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

// Usage of one model call. Cost is in US dollars.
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

	// assistant
	API          string `json:"api,omitempty"`
	Provider     string `json:"provider,omitempty"`
	Model        string `json:"model,omitempty"`
	Usage        *Usage `json:"usage,omitempty"`
	StopReason   string `json:"stopReason,omitempty"`
	ErrorMessage string `json:"errorMessage,omitempty"`

	// toolResult
	ToolCallID string `json:"toolCallId,omitempty"`
	ToolName   string `json:"toolName,omitempty"`
	Details    any    `json:"details,omitempty"`
	IsError    bool   `json:"isError,omitempty"`

	// compaction: the seq of the first message kept after the summary; 0 when none is.
	KeepFrom int `json:"keepFrom,omitempty"`

	Timestamp int64 `json:"timestamp"`

	// Seq is the message's place in the conversation (messages.seq); it is not part of the stored data.
	Seq int `json:"-"`
	// Compacted marks the message whose first block is a compaction's summary: that compaction's seq.
	Compacted int `json:"-"`
}

// Text joins the message's text blocks.
func (m *Message) Text() string {
	var b strings.Builder
	for _, c := range m.Content {
		if c.Type == "text" {
			b.WriteString(c.Text)
		}
	}
	return b.String()
}

// ToolCalls are the assistant's tool call blocks, in order.
func (m *Message) ToolCalls() []Block {
	var out []Block
	for _, c := range m.Content {
		if c.Type == "toolCall" {
			out = append(out, c)
		}
	}
	return out
}

// Images are the message's image blocks.
func (m *Message) Images() []Block {
	var out []Block
	for _, c := range m.Content {
		if c.Type == "image" && c.Data != "" {
			out = append(out, c)
		}
	}
	return out
}

// ResultText is a tool result's text, as the model saw it.
func (m *Message) ResultText() string {
	parts := make([]string, 0, len(m.Content))
	for _, c := range m.Content {
		if c.Type == "text" {
			parts = append(parts, c.Text)
		}
	}
	return strings.Join(parts, "\n")
}

// Stored is the message as kept in the conversation. Pictures stay, so the next run sends what this one did and
// the provider's cache carries over; they leave the context when there are too many (see trimImages) or with a
// compaction. A summary put in front of a kept message is not part of it.
func (m Message) Stored() Message {
	if m.Compacted != 0 && len(m.Content) > 0 {
		m.Content = m.Content[1:]
		m.Compacted = 0
	}
	return m
}

// WithoutImages drops picture data from messages, for a model that cannot see: it learns there was a picture.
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

// UserMessage is a prompt as stored.
func UserMessage(text string) Message {
	return Message{Role: RoleUser, Content: Content{{Type: "text", Text: text}}, Timestamp: now()}
}
