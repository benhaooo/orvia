package runs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"
	"uuid"

	"github.com/riverqueue/river"

	"orvia/internal/agent"
	"orvia/internal/confirmations"
	"orvia/internal/connectors"
	"orvia/internal/feishu"
	"orvia/internal/files"
	"orvia/internal/models"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
	"orvia/internal/platform/notify"
	"orvia/internal/platform/queue"
	"orvia/internal/sandbox"
	"orvia/internal/tasks"
)

type Worker struct {
	river.WorkerDefaults[queue.MessagesArgs]

	Pool          *db.Pool
	Models        *models.Service
	Notify        *notify.Hub
	Feishu        *feishu.Service
	Auth          *feishu.UserAuth
	Confirmations *confirmations.Service
	Tasks         *tasks.Service
	Connectors    *connectors.Service
	Sandbox       *sandbox.Service
	Jobs          Jobs

	q       *query.Queries
	mu      sync.Mutex
	running map[string]context.CancelCauseFunc

	stopping atomic.Bool
}

// errStopped 是员工点「停止」时的取消原因，用来和服务停止区分。
var errStopped = errors.New("stopped by the member")

func (w *Worker) Listen() {
	w.q = query.New(w.Pool)
	w.running = map[string]context.CancelCauseFunc{}
	w.Notify.Subscribe(notify.Abort, func(runID string) {
		w.mu.Lock()
		cancel := w.running[runID]
		w.mu.Unlock()
		if cancel != nil {
			cancel(errStopped)
		}
	})
}

// Recover 给每个没处理完的会话投递一个任务：上次异常退出时，run 可能停在 running，它的任务也要等很久才会重新派发。
// 别的 worker 正在处理的会话有锁保护，不受影响。
func (w *Worker) Recover(ctx context.Context) error {
	ids, err := w.q.UnfinishedConversations(ctx)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if _, err := w.Jobs.Insert(ctx, queue.MessagesArgs{ConversationID: id}, nil); err != nil {
			return err
		}
	}
	return nil
}

// Stopping 在服务开始停止时调用，之后不再接收新消息：不开始新的 run，也不并入正在执行的 run。
func (w *Worker) Stopping() { w.stopping.Store(true) }

func (w *Worker) Timeout(*river.Job[queue.MessagesArgs]) time.Duration { return queue.RunTimeout }

// 会话正忙，或服务正在停止时，过这么久再来。
const waitForTurn = 3 * time.Second

// Work 处理会话里等待的消息，每次最多开始一个 run，因为超时按任务的一次执行计算。还有等待的消息时，任务马上再执行一次。
//
// 消息不会漏：消息和它的任务在同一个事务里提交，而任务只有看到没有等待的消息时才结束。
func (w *Worker) Work(ctx context.Context, job *river.Job[queue.MessagesArgs]) error {
	convID := job.Args.ConversationID
	unlock, err := w.lock(ctx, convID)
	if err != nil {
		return err
	}
	if unlock == nil {
		return river.JobSnooze(waitForTurn)
	}
	defer unlock()

	if err := w.endLeftover(ctx, convID); err != nil {
		return err
	}
	if w.stopping.Load() {
		return river.JobSnooze(waitForTurn)
	}
	runID := uuid.New().String()
	// 先登记再开始：run 一提交，停止的通知就可能到。
	ctx, forget := w.stoppable(ctx, runID)
	defer forget()
	r, err := w.start(ctx, convID, runID)
	if err != nil || r == nil {
		return err
	}
	if err := w.execute(ctx, r); err != nil {
		return err
	}
	// 群聊里别人的消息、定时任务的下一次触发不会并入刚才的 run。
	_, err = w.q.NextMessage(context.WithoutCancel(ctx), convID)
	if db.NoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	return river.JobSnooze(0)
}

// lock 拿到会话锁，返回解锁函数；别的任务正在处理这个会话时，返回的函数为 nil。
func (w *Worker) lock(ctx context.Context, convID string) (unlock func(), err error) {
	conn, err := w.Pool.Acquire(ctx)
	if err != nil {
		return nil, err
	}
	q := query.New(conn)
	got, err := q.TryLockConversation(ctx, convID)
	if err != nil || !got {
		conn.Release()
		return nil, err
	}
	return func() {
		defer conn.Release()
		bg := context.WithoutCancel(ctx)
		if err := q.UnlockConversation(bg, convID); err != nil {
			// 会话锁跟着连接走：解锁失败时关掉这条连接，否则它回到连接池后锁一直不释放。
			slog.Warn("unlock conversation", "conversation", convID, "err", err)
			_ = conn.Conn().Close(bg)
		}
	}, nil
}

// stoppable 登记一个 run，员工停止它时取消返回的 ctx。
func (w *Worker) stoppable(ctx context.Context, runID string) (_ context.Context, forget func()) {
	ctx, cancel := context.WithCancelCause(ctx)
	w.mu.Lock()
	w.running[runID] = cancel
	w.mu.Unlock()
	return ctx, func() {
		w.mu.Lock()
		delete(w.running, runID)
		w.mu.Unlock()
		cancel(nil)
	}
}

// execute 执行一个已经开始的 run。返回错误表示结果没能存进数据库，run 还停在 running，任务重试时把它标为中断。
func (w *Worker) execute(ctx context.Context, r *run) error {
	bg := context.WithoutCancel(ctx)
	res, delivered, err := w.reply(ctx, r)
	if err != nil {
		return w.fail(bg, r, err)
	}
	return w.finish(bg, r, res, delivered)
}

// reply 让智能体回复，边执行边输出到网页和飞书。返回时这些输出都已结束，之后的推送不会排到它们前面。
func (w *Worker) reply(ctx context.Context, r *run) (res agent.RunResult, delivered []files.File, err error) {
	web := NewWebSink(w.Pool, r.ConversationID, r.ID)
	sink := TeeSink{web}
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("panic: %v", p)
		}
		sink.Drain()
	}()
	if err := w.prepare(ctx, r); err != nil {
		return res, nil, err
	}
	if r.card != nil {
		r.card.Start(ctx)
		sink = TeeSink{r.card, web}
	}
	res, delivered, err = w.runAgent(ctx, r, sink, web)
	if err != nil && errors.Is(context.Cause(ctx), errStopped) {
		// 还在准备时员工就点了停止，不算失败。
		return agent.RunResult{Aborted: true}, nil, nil
	}
	return res, delivered, err
}
