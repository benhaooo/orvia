package runs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/riverqueue/river"

	"orvia/internal/feishu"
	"orvia/internal/platform/db/query"
	"orvia/internal/tasks"
)

// TaskResultArgs 是一次定时任务 run 的交付：成功时把结果和成品发到目标，没有结果时只通知创建者；最后记下任务的最近状态。
type TaskResultArgs struct {
	RunID       string         `json:"runId"`
	TaskID      string         `json:"taskId"`
	Name        string         `json:"name"`
	Target      tasks.Target   `json:"target"`
	OwnerOpenID string         `json:"ownerOpenId,omitempty"`
	OwnerName   string         `json:"ownerName"`
	Text        string         `json:"text"`
	Files       []DeliveryFile `json:"files,omitempty"`
	// Failure 不为空表示执行没有得到结果，是要告诉创建者的原因；Aborted 时连通知也不发。
	Failure string `json:"failure,omitempty"`
	Aborted bool   `json:"aborted,omitempty"`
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
	if a.Failure != "" {
		retry, err := try(job.JobRow, w.Feishu, a.Target.AppID, func() error { return w.notifyOwner(ctx, a, a.Failure) })
		if retry {
			return err
		}
		return w.done(ctx, a, false, err)
	}
	retry, err := try(job.JobRow, w.Feishu, a.Target.AppID, func() error { return w.deliver(ctx, a) })
	if retry {
		return err
	}
	// 结果本来就是私聊发给创建者时，再发一条失败通知多半也到不了，不重复通知。
	if err != nil && (a.Target.Type != "feishu_user" || a.Target.ID != a.OwnerOpenID) {
		if nerr := w.notifyOwner(ctx, a, a.undelivered(err)); nerr != nil {
			slog.Warn("notify task owner", "task", a.Name, "err", nerr)
		}
	}
	return w.done(ctx, a, err == nil, err)
}

func (w *TaskResultWorker) deliver(ctx context.Context, a TaskResultArgs) error {
	t := a.Target
	toType, footer := "open_id", "可以在网页的「定时任务」里暂停或删除"
	if t.Type == "feishu_chat" {
		toType, footer = "chat_id", "由 "+a.OwnerName+" 创建的定时任务 · 以 "+a.OwnerName+" 的权限运行"
	}
	card := feishu.TaskResultCard(a.Name, a.Text, footer, false)
	if _, err := w.Feishu.Send(ctx, toType, t.ID, "interactive", card, msgUUID(a.RunID, "result")); err != nil {
		return err
	}
	for i, f := range a.Files {
		data, err := fileContent(ctx, w.Queries, f.ID)
		if err == nil {
			err = w.Feishu.SendFile(ctx, toType, t.ID, f.Name, data, msgUUID(a.RunID, fmt.Sprintf("file%d", i)))
		}
		if err != nil {
			return &fileError{name: f.Name, err: err}
		}
	}
	return nil
}

// 失败通知只发给创建者本人，不发往群聊。
func (w *TaskResultWorker) notifyOwner(ctx context.Context, a TaskResultArgs, why string) error {
	if a.Aborted || a.OwnerOpenID == "" {
		return nil
	}
	card := feishu.TaskResultCard(a.Name, why, "可以在网页的「定时任务」里查看运行记录", true)
	_, err := w.Feishu.Send(ctx, "open_id", a.OwnerOpenID, "interactive", card, msgUUID(a.RunID, "notify"))
	return err
}

// 记录失败只影响「定时任务」页面上的最近状态，不再重试：重试会重发已经送达的结果。
func (w *TaskResultWorker) done(ctx context.Context, a TaskResultArgs, ok bool, err error) error {
	if rerr := w.Tasks.RecordResult(ctx, a.TaskID, ok); rerr != nil {
		slog.Warn("record task result", "task", a.Name, "err", rerr)
	}
	if err == nil {
		return nil
	}
	slog.Error("task result not delivered", "task", a.Name, "run", a.RunID, "err", err)
	return river.JobCancel(err)
}

func (a TaskResultArgs) undelivered(err error) string {
	where := "飞书"
	if a.Target.Type == "feishu_chat" {
		where = "群「" + a.Target.Label + "」"
	}
	if fe, ok := errors.AsType[*fileError](err); ok {
		return "文件「" + fe.name + "」没能发到" + where
	}
	return "结果没能发到" + where
}

type fileError struct {
	name string
	err  error
}

func (e *fileError) Error() string { return "file " + e.name + ": " + e.err.Error() }
func (e *fileError) Unwrap() error { return e.err }
