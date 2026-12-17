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

// PreviewArgs 为一个文件生成预览内容。文件入库时投递，按先来后到执行；同一文件排队或执行期间只有一个任务，
// 员工打开时只在没有任务（例如之前的任务失败放弃了）时补投。
type PreviewArgs struct {
	FileID string `json:"fileId"`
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
func (s *Service) queuePreview(ctx context.Context, f File) {
	p, generated := s.producers[f.Preview]
	if !generated || s.Jobs == nil || p.ready(ctx) != nil {
		return
	}
	if _, err := s.enqueuePreview(ctx, f.ID); err != nil {
		slog.Warn("queue preview", "file", f.ID, "err", err)
	}
}

// enqueuePreview 投递预览任务；同一文件已有任务在排队或执行时不会新增，返回的是那个任务。
func (s *Service) enqueuePreview(ctx context.Context, fileID string) (*rivertype.JobInsertResult, error) {
	if s.Jobs == nil {
		return nil, ErrNoConverter
	}
	return s.Jobs.Insert(ctx, PreviewArgs{FileID: fileID}, nil)
}

func (s *Service) generatePreview(ctx context.Context, a PreviewArgs) error {
	f, err := s.q.PreviewSource(ctx, a.FileID)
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
	out, err := p.produce(ctx, source{Name: f.Name, Content: f.Content})
	if errors.Is(err, ErrCannotPreview) {
		return s.q.SetNoPreview(ctx, a.FileID)
	}
	if err != nil {
		return err
	}
	return s.q.SavePreview(ctx, query.SavePreviewParams{FileID: a.FileID, ContentType: out.Type, Body: out.Body})
}
