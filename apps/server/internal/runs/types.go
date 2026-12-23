package runs

import "orvia/internal/runs/source"

type Status string

const (
	StatusQueued    Status = "queued"
	StatusRunning   Status = "running"
	StatusSucceeded Status = "succeeded"
	StatusFailed    Status = "failed"
	StatusAborted   Status = "aborted"
	StatusMerged    Status = "merged"
)

type (
	Source            = source.Source
	SourceType        = source.SourceType
	Attachment        = source.Attachment
	AttachmentSummary = source.AttachmentSummary
	UIState           = source.UIState
)

const (
	SourceWeb       = source.SourceWeb
	SourceScheduled = source.SourceScheduled
	SourceFeishu    = source.SourceFeishu
)
