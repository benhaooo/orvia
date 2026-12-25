package runs

import (
	"context"
	"errors"

	"orvia/internal/agent"
	"orvia/internal/confirmations"
)

// Sink 是执行过程的实时输出，尽力而为。最终结果由交付任务发送，见 Worker.deliver。
type Sink interface {
	confirmations.Presenter
	Event(e agent.Event)
	// Drain 等已经收到的内容都输出完，之后不再输出。可以重复调用。
	Drain()
}

type TeeSink []Sink

func (t TeeSink) Event(e agent.Event) {
	for _, s := range t {
		s.Event(e)
	}
}

func (t TeeSink) ShowCard(ctx context.Context, c confirmations.Card) error {
	var err error
	for _, s := range t {
		err = errors.Join(err, s.ShowCard(ctx, c))
	}
	return err
}

func (t TeeSink) Drain() {
	for _, s := range t {
		s.Drain()
	}
}
