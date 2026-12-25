package timeline

import (
	"context"
	"time"

	"github.com/riverqueue/river"

	"orvia/internal/platform/db/query"
)

type CleanupArgs struct{}

func (CleanupArgs) Kind() string { return "live_events_cleanup" }

type CleanupWorker struct {
	river.WorkerDefaults[CleanupArgs]
	Queries *query.Queries
}

func Hourly() *river.PeriodicJob {
	return river.NewPeriodicJob(river.PeriodicInterval(time.Hour), func() (river.JobArgs, *river.InsertOpts) { return CleanupArgs{}, nil }, &river.PeriodicJobOpts{RunOnStart: true})
}

func (w *CleanupWorker) Work(ctx context.Context, _ *river.Job[CleanupArgs]) error {
	_, err := w.Queries.DeleteExpiredLiveEvents(ctx)
	return err
}
