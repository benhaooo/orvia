package queue

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertype"

	"orvia/internal/platform/db"
)

// RunArgs 对应一次已落库的执行任务。worker 每次处理该会话最早的待回复消息（即使不是本 job 触发的那条，每条消息也都有对应 job 兜底），会话忙碌时让出 worker 并发槽位等待。
// 任务本身失败不自动重试（agent 可能已发消息或建过子任务）；MaxAttempts=2 仅用于兜底中途崩溃的 worker，二次接手后会将其标记为中断。
type RunArgs struct {
	RunID string `json:"runId"`
}

func (RunArgs) Kind() string { return "run" }
func (RunArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: 2}
}

type TickArgs struct{}

func (TickArgs) Kind() string { return "scheduled_tick" }
func (TickArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: 1}
}

// TitleArgs 让 worker 为新的网页对话起短标题。Draft 是入队时写入的截取标题，生成结果只在标题仍是它时写回。
type TitleArgs struct {
	ConversationID string `json:"conversationId"`
	Draft          string `json:"draft"`
}

func (TitleArgs) Kind() string { return "conversation_title" }
func (TitleArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: Background, MaxAttempts: 3}
}

type Enqueuer interface {
	EnqueueRun(ctx context.Context, tx pgx.Tx, runID string) error
	EnqueueTitle(ctx context.Context, tx pgx.Tx, conversationID, draft string) error
}

// Background 队列承载无需实时等待的后台慢任务（如生成技能画像），单并发执行，避免挤占对话回复资源。
const Background = "background"

// Preview 队列用于生成文件预览（Office 转 PDF、表格解析），每个 worker 单并发串行处理，优先响应用户打开的文件。
const Preview = "preview"

// Delivery 队列承载外部平台的最终交付（飞书回复卡片、成品文件、定时任务结果），与执行任务分开限并发：平台缓慢或不可用时不占执行槽位和会话锁。
const Delivery = "delivery"

// UniqueWhileQueued 让同样参数的任务在排队或执行期间只有一个；已完成或已放弃的旧任务不会阻塞重新入队（例如技能被删后重装需要重新生成 profile）。
var UniqueWhileQueued = river.UniqueOpts{ByArgs: true, ByState: []rivertype.JobState{
	rivertype.JobStateAvailable, rivertype.JobStatePending,
	rivertype.JobStateRetryable, rivertype.JobStateRunning, rivertype.JobStateScheduled,
}}

// RunTimeout 限制单次执行的超时上限，包含最多 10 分钟的人工确认等待时间。
const RunTimeout = 30 * time.Minute

// StopWait 是停止时等待任务自己结束的时长，超过后取消剩余任务。部署时给进程的停止时限要比它长（见 deploy/compose.yaml 的 stop_grace_period）。
const StopWait = time.Minute

// Options 配置 River 客户端；未传 Workers 时仅用于入队（适用于仅作 gateway 的进程）。
type Options struct {
	Workers             *river.Workers
	Periodic            []*river.PeriodicJob
	Concurrency         int
	DeliveryConcurrency int
}

type Queue struct {
	Client *river.Client[pgx.Tx]
}

func New(pool *db.Pool, o Options) (*Queue, error) {
	cfg := &river.Config{
		// River 常规运行日志为 info 级别，这里过滤掉 info，只保留 warn 及以上日志。
		Logger:                      slog.New(warnOnly{slog.Default().Handler()}).With("component", "queue"),
		CompletedJobRetentionPeriod: 24 * time.Hour,
		JobTimeout:                  RunTimeout,
		SoftStopTimeout:             StopWait,
		// 超过该时间仍处于 running 的任务说明原 worker 已崩溃，由 River 回收并重新派发。
		RescueStuckJobsAfter: RunTimeout + 5*time.Minute,
	}
	if o.Workers != nil {
		cfg.Workers = o.Workers
		cfg.PeriodicJobs = o.Periodic
		cfg.Queues = map[string]river.QueueConfig{
			river.QueueDefault: {MaxWorkers: max(o.Concurrency, 1)}, Background: {MaxWorkers: 1}, Preview: {MaxWorkers: 1},
			Delivery: {MaxWorkers: max(o.DeliveryConcurrency, 1)},
		}
	}
	c, err := river.NewClient(riverpgxv5.New(pool), cfg)
	if err != nil {
		return nil, err
	}
	return &Queue{Client: c}, nil
}

// Stop 不再取新任务，等执行中的任务结束；StopWait 后取消剩余任务，再留 15 秒让它们写完失败状态。
// 仍写不完的 run，由下次启动的 runs.Worker.Recover 处理。
func (q *Queue) Stop() {
	slog.Info("stopping; waiting for running jobs", "max", StopWait)
	ctx, cancel := context.WithTimeout(context.Background(), StopWait+15*time.Second)
	defer cancel()
	if err := q.Client.Stop(ctx); err != nil {
		slog.Warn("some jobs did not stop in time", "err", err)
	}
}

func (q *Queue) EnqueueRun(ctx context.Context, tx pgx.Tx, runID string) error {
	_, err := q.Client.InsertTx(ctx, tx, RunArgs{RunID: runID}, nil)
	return err
}

func (q *Queue) EnqueueTitle(ctx context.Context, tx pgx.Tx, conversationID, draft string) error {
	_, err := q.Client.InsertTx(ctx, tx, TitleArgs{ConversationID: conversationID, Draft: draft}, nil)
	return err
}

func EveryMinute() *river.PeriodicJob {
	return river.NewPeriodicJob(river.PeriodicInterval(time.Minute), func() (river.JobArgs, *river.InsertOpts) {
		return TickArgs{}, nil
	}, &river.PeriodicJobOpts{RunOnStart: true})
}

type warnOnly struct{ slog.Handler }

func (h warnOnly) Enabled(ctx context.Context, l slog.Level) bool {
	return l >= slog.LevelWarn && h.Handler.Enabled(ctx, l)
}
func (h warnOnly) WithAttrs(a []slog.Attr) slog.Handler { return warnOnly{h.Handler.WithAttrs(a)} }
func (h warnOnly) WithGroup(n string) slog.Handler      { return warnOnly{h.Handler.WithGroup(n)} }
