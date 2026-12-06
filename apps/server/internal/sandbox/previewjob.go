package sandbox

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/riverqueue/river"

	"orvia/internal/platform/queue"
)

// PreviewQueue converts one file at a time per worker, highest priority first.
const PreviewQueue = queue.Preview

// Priorities in the preview queue (1 goes first): a file someone is waiting to see, then what the agent made, then
// attachments.
const (
	previewOpened = 1
	previewOutput = 2
	previewInput  = 3
)

// PreviewArgs makes a file's page images. Every file that can be previewed is queued when it is kept; opening one
// that is not ready queues it again as Opened, ahead of the rest, and whichever of the two runs first does the work.
type PreviewArgs struct {
	FileID string `json:"fileId"`
	Opened bool   `json:"opened,omitempty"`
}

func (PreviewArgs) Kind() string { return "file_preview" }
func (PreviewArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: PreviewQueue, MaxAttempts: 3, UniqueOpts: unqueued}
}

type PreviewWorker struct {
	river.WorkerDefaults[PreviewArgs]
	Sandbox *Service
}

func (w *PreviewWorker) Timeout(*river.Job[PreviewArgs]) time.Duration { return 4 * time.Minute }

func (w *PreviewWorker) Work(ctx context.Context, job *river.Job[PreviewArgs]) error {
	err := w.Sandbox.makePreview(ctx, job.Args.FileID)
	switch {
	case errors.Is(err, ErrNoCapacity):
		// Replies come first: wait for a place without using up a try.
		return river.JobSnooze(20 * time.Second)
	case errors.Is(err, errNoPreview):
		return river.JobCancel(err)
	}
	return err
}

// queuePreview asks for the page images of a file just kept, if it has pages and a sandbox can make them.
func (s *Service) queuePreview(ctx context.Context, tenantID, fileID, name, source string) {
	if s.Jobs == nil || !needsConversion(name) {
		return
	}
	if st, err := s.Settings(ctx, tenantID); err != nil || !st.Ready() {
		return
	}
	priority := previewOutput
	if source == "input" {
		priority = previewInput
	}
	if _, err := s.Jobs.Insert(ctx, PreviewArgs{FileID: fileID}, &river.InsertOpts{Priority: priority}); err != nil {
		slog.Warn("queue preview", "file", fileID, "err", err)
	}
}
