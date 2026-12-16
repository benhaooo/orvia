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

// PreviewArgs 为一个文件生成预览内容。文件入库时投递；同一文件排队或执行期间只有一个任务，员工打开时把排队中的任务提到最前。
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
func (s *Service) queuePreview(ctx context.Context, f File, source string) {
	p, generated := s.producers[f.Preview]
	if !generated || s.Jobs == nil || p.ready(ctx) != nil {
		return
	}
	priority := priorityOutput
	if source == SourceInput {
		priority = priorityInput
	}
	if _, err := s.enqueuePreview(ctx, f.ID, priority); err != nil {
		slog.Warn("queue preview", "file", f.ID, "err", err)
	}
}

func (s *Service) enqueuePreview(ctx context.Context, fileID string, priority int) (*rivertype.JobInsertResult, error) {
	if s.Jobs == nil {
		return nil, ErrNoConverter
	}
	res, err := s.Jobs.Insert(ctx, PreviewArgs{FileID: fileID}, &river.InsertOpts{Priority: priority})
	if err != nil || !res.UniqueSkippedAsDuplicate || res.Job.Priority <= priority || res.Job.State == rivertype.JobStateRunning {
		return res, err
	}
	// River 不能修改已入队任务的优先级：删掉还在排队的旧任务，按新优先级重新投递。
	// 删除时旧任务恰好开始执行会返回 ErrJobRunning，这时让它跑完即可。
	if _, err := s.Jobs.JobDelete(ctx, res.Job.ID); err != nil {
		if errors.Is(err, rivertype.ErrJobRunning) {
			return res, nil
		}
		if !errors.Is(err, rivertype.ErrNotFound) {
			return nil, err
		}
	}
	return s.Jobs.Insert(ctx, PreviewArgs{FileID: fileID}, &river.InsertOpts{Priority: priority})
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
