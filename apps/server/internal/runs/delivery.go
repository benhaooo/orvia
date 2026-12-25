package runs

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"orvia/internal/feishu"
	"orvia/internal/files"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
	"orvia/internal/platform/queue"
	"orvia/internal/tasks"
)

// Jobs 把后台任务放进队列。InsertTx 和业务数据在同一事务提交，回滚时任务也不会执行。
type Jobs interface {
	Insert(ctx context.Context, args river.JobArgs, opts *river.InsertOpts) (*rivertype.JobInsertResult, error)
	InsertTx(ctx context.Context, tx pgx.Tx, args river.JobArgs, opts *river.InsertOpts) (*rivertype.JobInsertResult, error)
}

// End 是一次 run 的结果。
type End struct {
	Text    string
	Error   string
	Aborted bool
	Files   []files.File
}

// deliver 在结束 run 的事务里登记交付任务，由它把结果发到飞书，不在执行中直接发送。结果只在网页显示时，没有要交付的。
func (w *Worker) deliver(ctx context.Context, tx pgx.Tx, r *run, end End) error {
	var job river.JobArgs
	switch {
	case r.card != nil:
		job = r.card.Reply(end)
	// 停止的 run 没有结果，也不通知创建人。
	case r.task != nil && r.task.Target.DeliverTo != tasks.DeliverWeb && !end.Aborted:
		job = TaskResultArgs{RunID: r.ID, ConversationID: r.ConversationID, Text: end.Text, Files: deliveryFiles(end.Files), Failure: end.Error}
	default:
		return nil
	}
	_, err := w.Jobs.InsertTx(ctx, tx, job, nil)
	return err
}

type feishuSender interface {
	AppID() string
	ReplyCard(ctx context.Context, messageID, card, uuid string) (string, error)
	PatchCard(ctx context.Context, messageID, card string) error
	ReplyFile(ctx context.Context, messageID, name string, data []byte, uuid string) error
	Send(ctx context.Context, toType, toID, msgType, content, uuid string) (string, error)
	SendFile(ctx context.Context, toType, toID, name string, data []byte, uuid string) error
}

// 交付任务失败时 River 从头重跑，已成功的消息靠固定的 uuid（见 msgUUID）由飞书去重；飞书只在 1 小时内去重，
// 所以重试必须在这之内结束。首次尝试前什么都没发过，只限制重试：入队超过 deliveryWindow 后不再重发。
// 窗口还要留出单次尝试的上限 deliveryTimeout，以及进程崩溃后 River 回收任务的延迟（queue.RunTimeout + 5 分钟）。
const (
	deliveryWindow  = 45 * time.Minute
	deliveryTimeout = 5 * time.Minute
)

var deliveryOpts = river.InsertOpts{Queue: queue.Delivery, MaxAttempts: 12}

var (
	errExpired = errors.New("delivery retries outlasted the Feishu dedupe window")
	// errNotLinked 表示收件人在当前应用下没有关联飞书：从来没关联过，或换应用后还没有重新关联。
	errNotLinked = errors.New("the recipient has no Feishu account in the current app")
)

func deliveryRetry(attempt int) time.Time {
	return time.Now().Add(min(15*time.Second<<min(attempt-1, 10), 5*time.Minute))
}

// msgUUID 是交付中每条消息的去重键：同一 run 的同一步每次重试都相同，不同步各不相同。run id 36 字符，加上步骤名不超过飞书的 50 字符上限。
func msgUUID(runID, step string) string { return runID + ":" + step }

func permanent(err error) bool {
	return feishu.Permanent(err) || db.NoRows(err) || errors.Is(err, feishu.ErrAppChanged) || errors.Is(err, errNotLinked)
}

// try 执行一次交付；retry 为 true 时把 err 交给 River 稍后重试，否则 err 为最终结果（nil 表示送达）。
func try(job *rivertype.JobRow, send func() error) (retry bool, err error) {
	if job.Attempt > 1 && time.Since(job.CreatedAt) > deliveryWindow {
		return false, errExpired
	}
	err = send()
	return err != nil && !permanent(err) && job.Attempt < job.MaxAttempts, err
}

// undelivered 记下没送达的原因 reason（写给员工看），并结束交付任务。原因没能存下时也不重试，否则会重发已经送达的部分。
func undelivered(ctx context.Context, q *query.Queries, runID, reason string, err error) error {
	slog.Error("not delivered", "run", runID, "reason", reason, "err", err)
	// 没送达可能就是因为这次尝试超时了，这时 ctx 已经取消。
	if err := q.SetDeliveryError(context.WithoutCancel(ctx), query.SetDeliveryErrorParams{ID: runID, DeliveryError: &reason}); err != nil {
		slog.Warn("record delivery error", "run", runID, "err", err)
	}
	return river.JobCancel(err)
}

type DeliveryFile struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// 任务参数只记文件 id，内容在交付时从 files 表读，不把成品复制进队列。
func deliveryFiles(list []files.File) []DeliveryFile {
	out := make([]DeliveryFile, len(list))
	for i, f := range list {
		out[i] = DeliveryFile{ID: f.ID, Name: f.Name}
	}
	return out
}

func fileContent(ctx context.Context, q *query.Queries, id string) ([]byte, error) {
	row, err := q.FileContent(ctx, id)
	return row.Content, err
}
