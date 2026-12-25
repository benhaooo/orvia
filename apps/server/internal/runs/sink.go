package runs

import (
	"context"
	"errors"

	"orvia/internal/actions"
	"orvia/internal/agent"
	"orvia/internal/platform/tooldesc"
)

type ToolInfo struct {
	Label string
	Desc  tooldesc.Desc
}

func (i ToolInfo) meta(args map[string]any) agent.ToolMeta {
	return agent.ToolMeta{Label: i.Label, Kind: i.Desc.Kind, Summary: i.Desc.SummaryOf(args)}
}

type Describe func(name string) ToolInfo

// Sink 是执行过程的实时输出，尽力而为。最终结果由交付任务发送，见 Worker.deliver。
type Sink interface {
	actions.Presenter
	Event(e agent.Event, describe Describe)
	// Drain 等已经收到的内容都输出完，之后不再输出。可以重复调用。
	Drain()
}

type TeeSink []Sink

func (t TeeSink) Event(e agent.Event, describe Describe) {
	for _, s := range t {
		s.Event(e, describe)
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

func (t TeeSink) Drain() {
	for _, s := range t {
		s.Drain()
	}
}
