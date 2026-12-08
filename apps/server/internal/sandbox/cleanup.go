package sandbox

import (
	"context"
	"time"

	"github.com/riverqueue/river"
)

type CleanupArgs struct{}

func (CleanupArgs) Kind() string { return "sandbox_cleanup" }
func (CleanupArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: 1}
}

// Every10Minutes 每 10 分钟触发一次清理，确保已删除会话的沙箱能尽快被回收。
func Every10Minutes() *river.PeriodicJob {
	return river.NewPeriodicJob(river.PeriodicInterval(10*time.Minute), func() (river.JobArgs, *river.InsertOpts) {
		return CleanupArgs{}, nil
	}, &river.PeriodicJobOpts{RunOnStart: true})
}

type CleanupWorker struct {
	river.WorkerDefaults[CleanupArgs]
	Sandbox *Service
}

func (w *CleanupWorker) Timeout(*river.Job[CleanupArgs]) time.Duration { return 10 * time.Minute }

func (w *CleanupWorker) Work(ctx context.Context, _ *river.Job[CleanupArgs]) error {
	return w.Sandbox.Cleanup(ctx)
}
