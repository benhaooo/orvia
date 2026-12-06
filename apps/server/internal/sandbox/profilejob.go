package sandbox

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"orvia/internal/platform/apperr"
	"orvia/internal/platform/db/query"
	"orvia/internal/platform/queue"
)

// BackgroundQueue is where profiles are written: slow work nobody waits for.
const BackgroundQueue = queue.Background

// Jobs inserts background jobs: the queue's River client.
type Jobs interface {
	Insert(ctx context.Context, args river.JobArgs, opts *river.InsertOpts) (*rivertype.JobInsertResult, error)
	InsertManyTx(ctx context.Context, tx pgx.Tx, params []river.InsertManyParams) ([]*rivertype.JobInsertResult, error)
}

// unqueued are the states in which a job for the same skill counts as already there; one that finished or gave up
// does not stop a new one (a skill deleted and installed again needs its profile again).
var unqueued = river.UniqueOpts{ByArgs: true, ByState: []rivertype.JobState{rivertype.JobStateAvailable, rivertype.JobStatePending,
	rivertype.JobStateRetryable, rivertype.JobStateRunning, rivertype.JobStateScheduled}}

// ProfileArgs writes a skill's profile if it still has none. Failures (the model being down) are retried with
// growing pauses, for days.
type ProfileArgs struct {
	TenantID string `json:"tenantId"`
	Name     string `json:"name"`
}

func (ProfileArgs) Kind() string { return "skill_profile" }
func (ProfileArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: BackgroundQueue, UniqueOpts: unqueued}
}

type ProfileWorker struct {
	river.WorkerDefaults[ProfileArgs]
	Sandbox *Service
}

func (w *ProfileWorker) Timeout(*river.Job[ProfileArgs]) time.Duration { return 3 * time.Minute }

func (w *ProfileWorker) Work(ctx context.Context, job *river.Job[ProfileArgs]) error {
	return w.Sandbox.fillProfile(ctx, job.Args.TenantID, job.Args.Name)
}

// ProfileBackfillArgs queues a profile for every skill without one: put in when a worker starts, for skills
// installed before profiles were jobs and for jobs that gave up.
type ProfileBackfillArgs struct{}

func (ProfileBackfillArgs) Kind() string { return "skill_profile_backfill" }
func (ProfileBackfillArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: BackgroundQueue, MaxAttempts: 3, UniqueOpts: unqueued}
}

type ProfileBackfillWorker struct {
	river.WorkerDefaults[ProfileBackfillArgs]
	Sandbox *Service
}

func (w *ProfileBackfillWorker) Work(ctx context.Context, _ *river.Job[ProfileBackfillArgs]) error {
	rows, err := w.Sandbox.q.SkillsWithoutProfile(ctx)
	if err != nil || len(rows) == 0 {
		return err
	}
	params := make([]river.InsertManyParams, len(rows))
	for i, r := range rows {
		params[i] = river.InsertManyParams{Args: ProfileArgs{TenantID: r.TenantID, Name: r.Name}}
	}
	_, err = river.ClientFromContext[pgx.Tx](ctx).InsertMany(ctx, params)
	return err
}

// queueProfiles asks for the profiles of skills just saved, in the same transaction.
func (s *Service) queueProfiles(ctx context.Context, tx pgx.Tx, tenantID string, names []string) error {
	if s.Jobs == nil || len(names) == 0 {
		return nil
	}
	params := make([]river.InsertManyParams, len(names))
	for i, n := range names {
		params[i] = river.InsertManyParams{Args: ProfileArgs{TenantID: tenantID, Name: n}}
	}
	_, err := s.Jobs.InsertManyTx(ctx, tx, params)
	return err
}

// fillProfile writes a skill's profile unless it has one; an admin's edit made meanwhile is kept.
func (s *Service) fillProfile(ctx context.Context, tenantID, name string) error {
	sk, err := s.skillInfo(ctx, tenantID, name)
	if errors.Is(err, apperr.ErrNotFound) {
		return nil // deleted meanwhile
	}
	if err != nil || sk.Profile != nil {
		return err
	}
	if s.Describe == nil && recommendedProfile(sk.Name, sk.SourceURL) == nil {
		return river.JobCancel(errors.New("no model configured to write skill profiles"))
	}
	p, err := s.writeProfile(ctx, tenantID, sk.Name, sk.SourceURL)
	if err != nil {
		return err
	}
	raw, err := profileJSON(p)
	if err != nil {
		return err
	}
	_, err = s.q.SetSkillProfileIfEmpty(ctx, query.SetSkillProfileIfEmptyParams{TenantID: tenantID, Name: name, Profile: raw})
	return err
}
