package runs

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"orvia/internal/actions"
	"orvia/internal/agent"
	"orvia/internal/files"
	"orvia/internal/platform/tooldesc"
)

type End struct {
	Text    string
	Error   string
	Aborted bool
	Files   []files.File
}

type ToolInfo struct {
	Label string
	Desc  tooldesc.Desc
}

func (i ToolInfo) meta(args map[string]any) agent.ToolMeta {
	return agent.ToolMeta{Label: i.Label, Kind: i.Desc.Kind, Summary: i.Desc.SummaryOf(args)}
}

type Describe func(name string) ToolInfo

// Start、Event、Show、Update 是执行中的实时输出，尽力而为；Finish 在结束 run 的事务里登记最终交付（如入队交付任务），
// 由独立的交付任务发出，不在执行中直接调用外部平台。
type Sink interface {
	actions.Presenter
	Start(ctx context.Context)
	Event(e agent.Event, describe Describe)
	Drain(ctx context.Context) error
	Finish(ctx context.Context, tx pgx.Tx, end End) error
}

type TeeSink []Sink

func (t TeeSink) Start(ctx context.Context) {
	for _, s := range t {
		s.Start(ctx)
	}
}

func (t TeeSink) Event(e agent.Event, describe Describe) {
	for _, s := range t {
		s.Event(e, describe)
	}
}

func (t TeeSink) Finish(ctx context.Context, tx pgx.Tx, end End) error {
	for _, s := range t {
		if err := s.Finish(ctx, tx, end); err != nil {
			return err
		}
	}
	return nil
}

func (t TeeSink) Show(ctx context.Context, c actions.ConfirmState) error {
	var err error
	for _, s := range t {
		err = errors.Join(err, s.Show(ctx, c))
	}
	return err
}

func (t TeeSink) Update(ctx context.Context, c actions.ConfirmState) error {
	var err error
	for _, s := range t {
		err = errors.Join(err, s.Update(ctx, c))
	}
	return err
}

func (t TeeSink) Drain(ctx context.Context) error {
	var err error
	for _, s := range t {
		err = errors.Join(err, s.Drain(ctx))
	}
	return err
}
