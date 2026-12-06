// Package queue is the job queue (River, on Postgres). Gateways insert jobs in the same transaction as the rows they
// belong to; workers execute them. Business code depends on the Enqueuer interface, not on River.
package queue

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"orvia/internal/platform/db"
)

// RunArgs is queued for each recorded run. The worker answers the conversation's oldest waiting message (which may
// be another; each message has a job, so all are reached), and waits without holding a worker while the
// conversation is busy. A run is never retried on failure (the agent may already have sent messages or created
// tasks); the second attempt only exists for a worker that died mid-run, and reports it as interrupted.
type RunArgs struct {
	RunID string `json:"runId"`
}

func (RunArgs) Kind() string { return "run" }
func (RunArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: 2}
}

// TickArgs checks for scheduled tasks that are due. Runs every minute on one node.
type TickArgs struct{}

func (TickArgs) Kind() string { return "scheduled_tick" }
func (TickArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: 1}
}

// Enqueuer adds jobs inside the caller's transaction.
type Enqueuer interface {
	EnqueueRun(ctx context.Context, tx pgx.Tx, runID string) error
}

// Background is the queue for slow work nobody waits for (writing skill profiles): one at a time, so it never
// takes a place a reply needs.
const Background = "background"

// Preview is the queue for page images of files: one at a time per worker, the files someone opened first.
const Preview = "preview"

// RunTimeout bounds one run, including up to 10 minutes waiting for a confirmation.
const RunTimeout = 30 * time.Minute

// Options configure the River client. Without Workers the client only inserts (a gateway-only process).
type Options struct {
	Workers     *river.Workers
	Periodic    []*river.PeriodicJob
	Concurrency int
}

// Queue is the River client.
type Queue struct {
	Client *river.Client[pgx.Tx]
}

func New(pool *db.Pool, o Options) (*Queue, error) {
	cfg := &river.Config{
		// River logs routine activity at info; keep only its warnings.
		Logger:                      slog.New(warnOnly{slog.Default().Handler()}).With("component", "queue"),
		CompletedJobRetentionPeriod: 24 * time.Hour,
		JobTimeout:                  RunTimeout,
		// A job still "running" after this belonged to a worker that died: hand it out again.
		RescueStuckJobsAfter: RunTimeout + 5*time.Minute,
	}
	if o.Workers != nil {
		cfg.Workers = o.Workers
		cfg.PeriodicJobs = o.Periodic
		cfg.Queues = map[string]river.QueueConfig{river.QueueDefault: {MaxWorkers: max(o.Concurrency, 1)}, Background: {MaxWorkers: 1}, Preview: {MaxWorkers: 1}}
	}
	c, err := river.NewClient(riverpgxv5.New(pool), cfg)
	if err != nil {
		return nil, err
	}
	return &Queue{Client: c}, nil
}

func (q *Queue) EnqueueRun(ctx context.Context, tx pgx.Tx, runID string) error {
	_, err := q.Client.InsertTx(ctx, tx, RunArgs{RunID: runID}, nil)
	return err
}

// EveryMinute is the scheduler's tick.
func EveryMinute() *river.PeriodicJob {
	return river.NewPeriodicJob(river.PeriodicInterval(time.Minute), func() (river.JobArgs, *river.InsertOpts) {
		return TickArgs{}, nil
	}, &river.PeriodicJobOpts{RunOnStart: true})
}

// warnOnly drops records below warning.
type warnOnly struct{ slog.Handler }

func (h warnOnly) Enabled(ctx context.Context, l slog.Level) bool {
	return l >= slog.LevelWarn && h.Handler.Enabled(ctx, l)
}
func (h warnOnly) WithAttrs(a []slog.Attr) slog.Handler { return warnOnly{h.Handler.WithAttrs(a)} }
func (h warnOnly) WithGroup(n string) slog.Handler      { return warnOnly{h.Handler.WithGroup(n)} }
