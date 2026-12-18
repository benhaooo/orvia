package events

import (
	"orvia/internal/actions"
	"orvia/internal/agent"
	"orvia/internal/files"
	"orvia/internal/sandbox"
)

type Data interface{ eventType() string }

type AttachmentData struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Size int64  `json:"size"`
}

type UserData struct {
	Text   string           `json:"text"`
	Name   string           `json:"name"`
	UserID *string          `json:"userId"`
	Via    string           `json:"via"`
	Files  []AttachmentData `json:"files,omitempty"`
}

type TextData struct {
	Seq   int    `json:"seq"`
	Delta string `json:"delta"`
}

type ToolStartData struct {
	Seq     int            `json:"seq"`
	ID      string         `json:"id"`
	Name    string         `json:"name"`
	Label   string         `json:"label"`
	Args    map[string]any `json:"args"`
	Kind    string         `json:"kind,omitempty"`
	Summary string         `json:"summary,omitempty"`
}

type ToolEndData struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Output string `json:"output"`
	MS     int64  `json:"ms"`
}

type ConfirmData actions.ConfirmState

type FilesData struct {
	Files []files.File `json:"files"`
}

type OutputsData struct {
	Files []sandbox.LiveOutput `json:"files"`
}

type RunStartData struct{}

type RunMergedData struct {
	Into string `json:"into"`
}

type RunEndData struct {
	Aborted bool            `json:"aborted"`
	Error   string          `json:"error,omitempty"`
	Usage   *agent.RunUsage `json:"usage,omitempty"`
}

type TitleData struct {
	Title string `json:"title"`
}

func (UserData) eventType() string { return "user" }

func (TextData) eventType() string { return "text" }

func (ToolStartData) eventType() string { return "tool_start" }

func (ToolEndData) eventType() string { return "tool_end" }

func (ConfirmData) eventType() string { return "confirm" }

func (FilesData) eventType() string { return "files" }

func (OutputsData) eventType() string { return "outputs" }

func (RunStartData) eventType() string { return "run_start" }

func (RunMergedData) eventType() string { return "run_merged" }

func (RunEndData) eventType() string { return "run_end" }

func (TitleData) eventType() string { return "title" }
