package runs

import (
	"context"
	"errors"

	"orvia/internal/actions"
	"orvia/internal/agent"
	"orvia/internal/files"
	"orvia/internal/platform/tooldesc"
)

type End struct {
	Text    string
	Error   string
	Aborted bool
	Usage   *agent.RunUsage
	Files   []files.File
}

type ToolInfo struct {
	Label string
	Desc  tooldesc.Desc
}

type Describe func(name string) ToolInfo

type Sink interface {
	actions.Presenter
	Start(ctx context.Context)
	Event(e agent.Event, describe Describe)
	Drain(ctx context.Context) error
	Finish(ctx context.Context, end End)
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

func (t TeeSink) Finish(ctx context.Context, end End) {
	for _, s := range t {
		s.Finish(ctx, end)
	}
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
