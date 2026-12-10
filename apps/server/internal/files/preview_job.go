package files

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
	"orvia/internal/platform/queue"
)

// 任务优先级（数字越小越优先）：员工正在打开的文件 > 智能体做的成品 > 员工上传的附件。
const (
	priorityOpened = 1
	priorityOutput = 2
	priorityInput  = 3
)

// PreviewArgs 为一个文件生成预览内容。文件入库时投递一次；员工打开时还没生成好，再带 Opened 投递一次排到最前。
// 两个任务谁先执行谁生成，另一个看到已经生成就直接结束。
type PreviewArgs struct {
	TenantID string `json:"tenantId"`
	FileID   string `json:"fileId"`
	Opened   bool   `json:"opened,omitempty"`
}

func (PreviewArgs) Kind() string { return "file_preview" }
func (PreviewArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: queue.Preview, MaxAttempts: 3, UniqueOpts: queue.UniqueWhileQueued}
}

type PreviewWorker struct {
	river.WorkerDefaults[PreviewArgs]
	Files *Service
}

func (w *PreviewWorker) Timeout(*river.Job[PreviewArgs]) time.Duration { return 4 * time.Minute }

func (w *PreviewWorker) Work(ctx context.Context, job *river.Job[PreviewArgs]) error {
	err := w.Files.generatePreview(ctx, job.Args)
	switch {
	case errors.Is(err, ErrBusy):
		// 对话优先：沙箱名额满时延后重试，不消耗 MaxAttempts。
		return river.JobSnooze(20 * time.Second)
	case errors.Is(err, ErrNoConverter):
		return river.JobCancel(err)
	}
	return err
}

// queuePreview 在文件入库后投递预览任务。只有需要生成预览内容的方式才投递。
func (s *Service) queuePreview(ctx context.Context, tenantID string, f File, source string) {
	p, generated := s.producers[f.Preview]
	if !generated || s.Jobs == nil || p.ready(ctx, tenantID) != nil {
		return
	}
	priority := priorityOutput
	if source == SourceInput {
		priority = priorityInput
	}
	if _, err := s.enqueuePreview(ctx, tenantID, f.ID, priority, false); err != nil {
		slog.Warn("queue preview", "file", f.ID, "err", err)
	}
}

func (s *Service) enqueuePreview(ctx context.Context, tenantID, fileID string, priority int, opened bool) (*rivertype.JobInsertResult, error) {
	if s.Jobs == nil {
		return nil, ErrNoConverter
	}
	return s.Jobs.Insert(ctx, PreviewArgs{TenantID: tenantID, FileID: fileID, Opened: opened}, &river.InsertOpts{Priority: priority})
}

func (s *Service) generatePreview(ctx context.Context, a PreviewArgs) error {
	f, err := s.q.PreviewSource(ctx, query.PreviewSourceParams{ID: a.FileID, TenantID: a.TenantID})
	if db.NoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if f.HasPreview != nil {
		return nil
	}
	p, generated := s.producers[PreviewOf(f.Name, f.Size)]
	if !generated {
		return nil
	}
	out, err := p.produce(ctx, a.TenantID, source{Name: f.Name, Content: f.Content})
	if errors.Is(err, ErrCannotPreview) {
		return s.q.SetNoPreview(ctx, query.SetNoPreviewParams{ID: a.FileID, TenantID: a.TenantID})
	}
	if err != nil {
		return err
	}
	return s.q.SavePreview(ctx, query.SavePreviewParams{FileID: a.FileID, TenantID: a.TenantID, ContentType: out.Type, Body: out.Body})
}
