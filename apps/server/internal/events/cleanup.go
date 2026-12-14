package events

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
	tenants, err := w.Queries.CleanupTenants(ctx)
	if err != nil {
		return err
	}
	for _, id := range tenants {
		if _, err := w.Queries.DeleteExpiredLiveEvents(ctx, id); err != nil {
			return err
		}
	}
	return nil
}
