package sandbox

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/riverqueue/river"

	"orvia/internal/platform/queue"
)

const PreviewQueue = queue.Preview

// 预览队列优先级（数字越小越优先）：用户正在打开等待查看的文件 > 智能体生成的文件 > 用户上传的附件。
const (
	previewOpened = 1
	previewOutput = 2
	previewInput  = 3
)

// PreviewArgs 用于为文件生成预览 PDF。支持预览的文件在入库时就会入队；若用户打开时尚未就绪，
// 会以 Opened 标记高优先级再次入队，两个任务中先执行到的那个完成实际转换。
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
		// 对话响应优先：沙箱名额已满时延后重试，不消耗任务的 MaxAttempts 次数。
		return river.JobSnooze(20 * time.Second)
	case errors.Is(err, errNoPreview):
		return river.JobCancel(err)
	}
	return err
}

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
