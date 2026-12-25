package runs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/riverqueue/river"

	"orvia/internal/feishu"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
	"orvia/internal/tasks"
)

// TaskResultArgs 是一次定时任务 run 的交付：把结果和成品发到任务指定的地方；没有得到结果时，只通知创建人。
// 发到哪、创建人的飞书账号都在交付时现查，所以换应用、重新关联之后也能发对地方。
type TaskResultArgs struct {
	RunID          string         `json:"runId"`
	ConversationID string         `json:"conversationId"`
	Text           string         `json:"text"`
	Files          []DeliveryFile `json:"files,omitempty"`
	// Failure 不为空表示没有得到结果，内容是要告诉创建人的原因。
	Failure string `json:"failure,omitempty"`
}

func (TaskResultArgs) Kind() string                 { return "task_result" }
func (TaskResultArgs) InsertOpts() river.InsertOpts { return deliveryOpts }

type TaskResultWorker struct {
	river.WorkerDefaults[TaskResultArgs]
	Feishu  feishuSender
	Queries *query.Queries
	Tasks   *tasks.Service
}

func (w *TaskResultWorker) Timeout(*river.Job[TaskResultArgs]) time.Duration { return deliveryTimeout }

func (w *TaskResultWorker) NextRetry(job *river.Job[TaskResultArgs]) time.Time {
	return deliveryRetry(job.Attempt)
}

func (w *TaskResultWorker) Work(ctx context.Context, job *river.Job[TaskResultArgs]) error {
	a := job.Args
	t, err := w.Tasks.OfConversation(ctx, a.ConversationID)
	if err != nil {
		return err
	}
	if a.Failure != "" {
		retry, err := try(job.JobRow, func() error { return w.notifyOwner(ctx, a.RunID, t, a.Failure) })
		if retry || err == nil {
			return err
		}
		// run 已经记为失败，创建人在任务列表里看得到。
		slog.Warn("could not notify the task owner", "run", a.RunID, "err", err)
		return river.JobCancel(err)
	}
	retry, err := try(job.JobRow, func() error { return w.deliver(ctx, a, t) })
	if retry || err == nil {
		return err
	}
	reason := whyUndelivered(t, err)
	// 结果本来就私聊发给创建人时，再发一条通知多半也到不了，不重复通知。
	if t.Target.DeliverTo == tasks.DeliverGroup {
		if err := w.notifyOwner(ctx, a.RunID, t, reason); err != nil {
			slog.Warn("could not notify the task owner", "run", a.RunID, "err", err)
		}
	}
	return undelivered(ctx, w.Queries, a.RunID, reason, err)
}

func (w *TaskResultWorker) deliver(ctx context.Context, a TaskResultArgs, t *tasks.Task) error {
	if w.Feishu.AppID() == "" {
		return feishu.ErrNotConfigured
	}
	var toType, toID, footer string
	if t.Target.DeliverTo == tasks.DeliverGroup {
		toType, toID, footer = "chat_id", *t.Target.ChatID, "由 "+t.OwnerName+" 创建的定时任务 · 以 "+t.OwnerName+" 的权限运行"
	} else {
		openID, err := w.ownerOpenID(ctx, t)
		if err != nil {
			return err
		}
		toType, toID, footer = "open_id", openID, "可以在网页的「定时任务」里暂停或删除"
	}
	card := feishu.TaskResultCard(t.Name, a.Text, footer, false)
	if _, err := w.Feishu.Send(ctx, toType, toID, "interactive", card, msgUUID(a.RunID, "result")); err != nil {
		return err
	}
	for i, f := range a.Files {
		data, err := fileContent(ctx, w.Queries, f.ID)
		if err == nil {
			err = w.Feishu.SendFile(ctx, toType, toID, f.Name, data, msgUUID(a.RunID, fmt.Sprintf("file%d", i)))
		}
		if err != nil {
			return &fileError{name: f.Name, err: err}
		}
	}
	return nil
}

// ownerOpenID 查创建人在当前应用下的 open_id，没有关联时返回 errNotLinked。
func (w *TaskResultWorker) ownerOpenID(ctx context.Context, t *tasks.Task) (string, error) {
	id, err := w.Queries.FeishuOpenID(ctx, t.UserID)
	if db.NoRows(err) {
		return "", errNotLinked
	}
	return id, err
}

// notifyOwner 私聊通知创建人，不发往群聊。他没有关联飞书时什么都不做，可以在网页的任务列表里看到。
func (w *TaskResultWorker) notifyOwner(ctx context.Context, runID string, t *tasks.Task, why string) error {
	openID, err := w.ownerOpenID(ctx, t)
	if errors.Is(err, errNotLinked) {
		return nil
	}
	if err != nil {
		return err
	}
	card := feishu.TaskResultCard(t.Name, why, "可以在网页的「定时任务」里查看运行记录", true)
	_, err = w.Feishu.Send(ctx, "open_id", openID, "interactive", card, msgUUID(runID, "notify"))
	return err
}

// whyUndelivered 说明结果为什么没送达，写给创建人看。
func whyUndelivered(t *tasks.Task, err error) string {
	switch {
	case errors.Is(err, errNotLinked):
		return "没有关联飞书，结果没能发出去。在个人页面关联后，下次会照常发送"
	case errors.Is(err, feishu.ErrNotConfigured):
		return "企业没有接入飞书，结果没能发出去"
	}
	what := "结果"
	if fe, ok := errors.AsType[*fileError](err); ok {
		what = "文件「" + fe.name + "」"
	}
	return what + "没能" + t.Target.Describe()
}

type fileError struct {
	name string
	err  error
}

func (e *fileError) Error() string { return "file " + e.name + ": " + e.err.Error() }
func (e *fileError) Unwrap() error { return e.err }
