package conversations

import (
	"orvia/internal/actions"
	"orvia/internal/events"
	"orvia/internal/files"
	"orvia/internal/platform/httpx"
	"orvia/internal/sandbox"
)

type TimelineSnapshot struct {
	Items            []TimelineItem                  `json:"items"`
	Open             []string                        `json:"open"`
	Runs             map[string]runTimes             `json:"runs"`
	LiveOutputsByRun map[string][]sandbox.LiveOutput `json:"liveOutputsByRun"`
	LiveCursor       int64                           `json:"liveCursor"`
	HasMore          bool                            `json:"hasMore"`
	NextBefore       *string                         `json:"nextBefore"`
}

type runTimes struct {
	Start *httpx.Time `json:"start,omitempty"`
	End   *httpx.Time `json:"end,omitempty"`
}

type (
	TimelineItem interface{ timelineItem() }
	itemBase     struct {
		Kind string `json:"kind"`
		Key  string `json:"key"`
	}
)

func (itemBase) timelineItem() {}

type userItem struct {
	itemBase
	RunID string     `json:"runId"`
	At    httpx.Time `json:"at"`
	events.UserData
}

type assistantItem struct {
	itemBase
	RunID string `json:"runId"`
	Text  string `json:"text"`
	// 仅持久消息携带序号，以跳过快照之后才抵达的同一消息增量。
	PersistedSeq int32 `json:"persistedSeq,omitempty"`
}
type toolItem struct {
	itemBase
	RunID    string         `json:"runId"`
	ID       string         `json:"id"`
	Name     string         `json:"name"`
	Label    string         `json:"label"`
	Args     map[string]any `json:"args"`
	ToolKind string         `json:"toolKind,omitempty"`
	Summary  string         `json:"summary,omitempty"`
	Done     bool           `json:"done"`
	*toolResult
}
type toolResult struct {
	OK     bool   `json:"ok"`
	Output string `json:"output"`
	MS     int64  `json:"ms"`
}
type confirmItem struct {
	itemBase
	actions.ConfirmState
}
type filesItem struct {
	itemBase
	RunID string       `json:"runId"`
	Files []files.File `json:"files"`
}
type noticeItem struct {
	itemBase
	Level string `json:"level"`
	Text  string `json:"text"`
}
