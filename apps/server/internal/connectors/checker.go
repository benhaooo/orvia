package connectors

import (
	"context"
	"log/slog"
	"time"

	"github.com/riverqueue/river"

	"orvia/internal/platform/db/query"
)

// CheckArgs re-checks connectors not checked for a day: health, and tools added or removed on the server.
type CheckArgs struct{}

func (CheckArgs) Kind() string { return "connectors_check" }
func (CheckArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: 1}
}

// Hourly is the check's schedule; each connector is checked at most once a day.
func Hourly() *river.PeriodicJob {
	return river.NewPeriodicJob(river.PeriodicInterval(time.Hour), func() (river.JobArgs, *river.InsertOpts) {
		return CheckArgs{}, nil
	}, &river.PeriodicJobOpts{RunOnStart: true})
}

type CheckWorker struct {
	river.WorkerDefaults[CheckArgs]
	Connectors *Service
}

func (w *CheckWorker) Timeout(*river.Job[CheckArgs]) time.Duration { return 20 * time.Minute }

func (w *CheckWorker) Work(ctx context.Context, _ *river.Job[CheckArgs]) error {
	s := w.Connectors
	list, err := s.q.ConnectorsToCheck(ctx)
	if err != nil {
		return err
	}
	for i := range list {
		c := &list[i]
		// An employee-authorized connector is checked with the grant of whoever tested it last; the others
		// sign as the system.
		p := Person{UserID: "orvia-check", Name: "Orvia 每日检查", TenantID: c.TenantID}
		if c.CheckedBy != nil {
			p = s.PersonOf(ctx, c.TenantID, *c.CheckedBy, "")
		}
		cctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		res, err := s.check(cctx, c, p, false)
		cancel()
		switch {
		case err != nil:
			slog.Warn("connector check", "connector", c.ID, "err", err)
		case res.NeedsAuth:
			detail := "每日检查用的授权已失效，请管理员重新测试连接"
			_ = s.q.SetConnectorStatus(ctx, query.SetConnectorStatusParams{ID: c.ID, Status: "error", Detail: &detail})
		case !res.OK:
			slog.Info("connector check failed", "connector", c.ID, "err", res.Error)
		case res.Added > 0 || res.Removed > 0:
			slog.Info("connector tools changed", "connector", c.ID, "added", res.Added, "removed", res.Removed)
		}
	}
	return nil
}
