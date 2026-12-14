package runs

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/riverqueue/river"

	"orvia/internal/actions"
	"orvia/internal/connectors"
	"orvia/internal/feishu"
	"orvia/internal/models"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
	"orvia/internal/platform/notify"
	"orvia/internal/platform/queue"
	"orvia/internal/sandbox"
	"orvia/internal/tasks"
)

type Worker struct {
	river.WorkerDefaults[queue.RunArgs]

	Pool       *db.Pool
	Models     *models.Service
	Notify     *notify.Hub
	Feishu     *feishu.Service
	Auth       *feishu.UserAuth
	Actions    *actions.Service
	Tasks      *tasks.Service
	Connectors *connectors.Service
	Sandbox    *sandbox.Service

	q       *query.Queries
	mu      sync.Mutex
	running map[string]context.CancelFunc
}

func (w *Worker) Listen() {
	w.q = query.New(w.Pool)
	w.running = map[string]context.CancelFunc{}
	w.Notify.Subscribe(notify.Abort, func(runID string) {
		w.mu.Lock()
		cancel := w.running[runID]
		w.mu.Unlock()
		if cancel != nil {
			cancel()
		}
	})
}

func (w *Worker) Timeout(*river.Job[queue.RunArgs]) time.Duration { return queue.RunTimeout }

type run struct {
	query.RunRow
	Source Source
}

func (w *Worker) load(ctx context.Context, id string) (*run, error) {
	row, err := w.q.Run(ctx, id)
	if err != nil {
		return nil, err
	}
	r := &run{RunRow: row}
	_ = json.Unmarshal(row.Source, &r.Source)
	return r, nil
}

// 对话正忙时，排队任务让出 worker 后重新检查的等待间隔。
const waitForTurn = 3 * time.Second

func (w *Worker) Work(ctx context.Context, job *river.Job[queue.RunArgs]) error {
	pending, err := w.load(ctx, job.Args.RunID)
	if db.NoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	conn, err := w.Pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	lock := query.New(conn)
	got, err := lock.TryLockConversation(ctx, pending.ConversationID)
	if err != nil {
		return err
	}
	if !got {
		return river.JobSnooze(waitForTurn)
	}
	defer func() {
		if err := lock.UnlockConversation(context.WithoutCancel(ctx), pending.ConversationID); err != nil {
			// 会话级锁跟着连接走：解锁失败时关掉这条连接，否则它回到连接池后锁一直不释放。
			slog.Warn("unlock conversation", "conversation", pending.ConversationID, "err", err)
			_ = conn.Conn().Close(context.WithoutCancel(ctx))
		}
	}()

	// 实际执行的未必是当前 job 对应的 run：同一对话按创建时间从早到晚依次处理，当前 job 对应的消息可能已被更早的 run 合并处理；每条消息都有独立 job，因此不会漏掉任何排队消息。
	for range 10 {
		id, err := w.q.NextConversationRun(ctx, pending.ConversationID)
		if db.NoRows(err) {
			return nil
		}
		if err != nil {
			return err
		}
		r, err := w.load(ctx, id)
		if err != nil {
			return err
		}
		if Status(r.Status) == StatusRunning {
			if err := w.interrupted(ctx, r); err != nil {
				return err
			}
			continue
		}
		if handled, err := w.execute(ctx, r); err != nil || handled {
			return err
		}
	}
	return nil
}

// execute 返回 false 表示这个 run 在启动前已不再排队（例如被停止），调用方接着取下一个。
func (w *Worker) execute(jobCtx context.Context, r *run) (handled bool, err error) {
	bg := context.WithoutCancel(jobCtx)
	ctx, cancel := context.WithCancel(jobCtx)
	defer cancel()
	w.mu.Lock()
	w.running[r.ID] = cancel
	w.mu.Unlock()
	defer func() {
		w.mu.Lock()
		delete(w.running, r.ID)
		w.mu.Unlock()
	}()

	var sink Sink
	defer func() {
		if p := recover(); p != nil {
			handled, err = true, w.failEarly(bg, r, sink, fmt.Errorf("panic: %v", p))
		}
	}()
	conv, err := w.q.Conversation(ctx, r.ConversationID)
	if err != nil {
		return true, w.failEarly(bg, r, nil, err)
	}
	ag, err := w.q.AgentByID(ctx, r.AgentID)
	if err != nil {
		return true, w.failEarly(bg, r, nil, err)
	}
	var task *taskInfo
	if r.Source.Type == SourceScheduled {
		task = w.taskInfo(ctx, r.Source.TaskID)
	}
	started, err := w.start(ctx, r, task)
	if err != nil {
		return true, w.failEarly(bg, r, nil, err)
	}
	if !started {
		return false, nil
	}
	web := NewWebSink(w.Pool, r.TenantID, r.ConversationID, r.ID)
	sink = w.sinkFor(r, task, web)
	sink.Start(ctx)
	res, files, err := w.runAgent(ctx, r, conv, ag, task, sink, web)
	if err != nil {
		return true, w.failEarly(bg, r, sink, err)
	}
	return true, w.finish(bg, r, sink, res, files)
}
