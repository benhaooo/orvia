package runs

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"

	"orvia/internal/actions"
	"orvia/internal/agent"
	"orvia/internal/tasks"
)

// ScheduledSink 只负责定时任务的最终交付；执行过程无人值守，实时输出只写网页（与 WebSink 一起放进 TeeSink）。
type ScheduledSink struct {
	Jobs        Jobs
	RunID       string
	TaskID      string
	Name        string
	Target      tasks.Target
	OwnerOpenID string
	OwnerName   string
}

func (s *ScheduledSink) Start(context.Context)                              {}
func (s *ScheduledSink) Event(agent.Event, Describe)                        {}
func (s *ScheduledSink) Drain(context.Context) error                        { return nil }
func (s *ScheduledSink) Show(context.Context, actions.ConfirmState) error   { return nil }
func (s *ScheduledSink) Update(context.Context, actions.ConfirmState) error { return nil }

func (s *ScheduledSink) Finish(ctx context.Context, tx pgx.Tx, end End) error {
	a := TaskResultArgs{
		RunID: s.RunID, TaskID: s.TaskID, Name: s.Name, Target: s.Target, OwnerOpenID: s.OwnerOpenID, OwnerName: s.OwnerName,
		Text: end.Text, Files: deliveryFiles(end.Files), Aborted: end.Aborted,
	}
	if end.Error != "" || end.Aborted || strings.TrimSpace(end.Text) == "" {
		a.Failure = end.Error
		switch {
		case a.Failure != "":
		case end.Aborted:
			a.Failure = "已停止"
		default:
			a.Failure = "没有得到结果"
		}
	}
	_, err := s.Jobs.InsertTx(ctx, tx, a, nil)
	return err
}
