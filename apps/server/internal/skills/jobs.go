package skills

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"orvia/internal/models"
	"orvia/internal/platform/apperr"
	"orvia/internal/platform/db/query"
	"orvia/internal/platform/queue"
)

type Jobs interface {
	InsertManyTx(ctx context.Context, tx pgx.Tx, params []river.InsertManyParams) ([]*rivertype.JobInsertResult, error)
}

type ProfileArgs struct {
	Name string `json:"name"`
}

func (ProfileArgs) Kind() string { return "skill_profile" }
func (ProfileArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: queue.Background, UniqueOpts: queue.UniqueWhileQueued}
}

type ProfileWorker struct {
	river.WorkerDefaults[ProfileArgs]
	Skills *Service
}

func (w *ProfileWorker) Timeout(*river.Job[ProfileArgs]) time.Duration { return 3 * time.Minute }

func (w *ProfileWorker) Work(ctx context.Context, job *river.Job[ProfileArgs]) error {
	return w.Skills.fillProfile(ctx, job.Args.Name)
}

type ProfileBackfillArgs struct{}

func (ProfileBackfillArgs) Kind() string { return "skill_profile_backfill" }
func (ProfileBackfillArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: queue.Background, MaxAttempts: 3, UniqueOpts: queue.UniqueWhileQueued}
}

type ProfileBackfillWorker struct {
	river.WorkerDefaults[ProfileBackfillArgs]
	Skills *Service
}

func (w *ProfileBackfillWorker) Work(ctx context.Context, _ *river.Job[ProfileBackfillArgs]) error {
	names, err := w.Skills.q.SkillsWithoutProfile(ctx)
	if err != nil || len(names) == 0 {
		return err
	}
	params := make([]river.InsertManyParams, len(names))
	for i, name := range names {
		params[i] = river.InsertManyParams{Args: ProfileArgs{Name: name}}
	}
	_, err = river.ClientFromContext[pgx.Tx](ctx).InsertMany(ctx, params)
	return err
}

func (s *Service) queueProfiles(ctx context.Context, tx pgx.Tx, names []string) error {
	params := make([]river.InsertManyParams, len(names))
	for i, n := range names {
		params[i] = river.InsertManyParams{Args: ProfileArgs{Name: n}}
	}
	_, err := s.Jobs.InsertManyTx(ctx, tx, params)
	return err
}

// fillProfile 只给还没有名片的技能写名片；管理员在此期间手动写过时，保留管理员写的。
func (s *Service) fillProfile(ctx context.Context, name string) error {
	sk, err := s.info(ctx, name)
	if errors.Is(err, apperr.ErrNotFound) {
		return nil // 技能在此期间已被删除
	}
	if err != nil || sk.Profile != nil {
		return err
	}
	p, err := s.writeProfile(ctx, sk.Name, sk.SourceURL)
	if _, ok := models.IsUnavailable(err); ok {
		// 没有可用的默认模型：重试也不会成功。worker 下次启动时会为还没有名片的技能重新投递。
		return river.JobCancel(err)
	}
	if err != nil {
		return err
	}
	raw, _ := json.Marshal(p)
	_, err = s.q.SetSkillProfileIfEmpty(ctx, query.SetSkillProfileIfEmptyParams{Name: name, Profile: raw})
	return err
}
