package runs

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"orvia/internal/actions"
	"orvia/internal/agent"
	"orvia/internal/events"
	"orvia/internal/platform/db"
)

const (
	coalesce     = 60 * time.Millisecond
	compactLabel = "整理上下文"
)

type WebSink struct {
	mu      sync.Mutex
	pending string
	seq     int
	cancel  context.CancelFunc
	timer   *time.Timer
	jobs    chan webJob
	done    chan struct{}
	closed  bool
}

type webJob struct {
	data events.Data
	ack  chan error
}

func NewWebSink(pool *db.Pool, convID, runID string) *WebSink {
	writer, stop := context.WithCancel(context.Background())
	s := &WebSink{cancel: stop, jobs: make(chan webJob, 1024), done: make(chan struct{})}
	go func() {
		defer close(s.done)
		defer stop()
		for j := range s.jobs {
			if writer.Err() != nil {
				return
			}
			ctx, cancel := context.WithTimeout(writer, 10*time.Second)
			err := db.Tx(ctx, pool, func(tx pgx.Tx) error {
				_, err := events.Emit(ctx, tx, convID, &runID, j.data)
				return err
			})
			cancel()
			if err != nil {
				slog.Warn("write live event", "run", runID, "err", err)
			}
			if j.ack != nil {
				j.ack <- err
			}
		}
	}()
	return s
}

func (s *WebSink) enqueue(j webJob) {
	select {
	case s.jobs <- j:
	default:
		slog.Warn("live event queue full")
		if j.ack != nil {
			j.ack <- errors.New("live event queue full")
		}
	}
}

func (s *WebSink) flushText() {
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	if s.pending != "" {
		s.enqueue(webJob{data: events.TextData{Seq: s.seq, Delta: s.pending}})
		s.pending = ""
	}
}

func (s *WebSink) Start(context.Context) {}

// 网页的结束事件由结束 run 的事务直接写入，这里无需另外交付。
func (s *WebSink) Finish(context.Context, pgx.Tx, End) error { return nil }

func (s *WebSink) Event(e agent.Event, describe Describe) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	if e.Type == "text" {
		if s.seq != e.Seq {
			s.flushText()
			s.seq = e.Seq
		}
		s.pending += e.Delta
		if s.timer == nil {
			s.timer = time.AfterFunc(coalesce, func() {
				s.mu.Lock()
				defer s.mu.Unlock()
				if s.closed {
					return
				}
				s.flushText()
			})
		}
		return
	}
	s.flushText()
	switch e.Type {
	case "tool_start":
		info := describe(e.Name)
		data := events.ToolStartData{Seq: e.Seq, ID: e.ToolCallID, Name: e.Name, Label: info.Label, Args: e.Args, Kind: info.Desc.Kind}
		data.Summary = info.Desc.SummaryOf(e.Args)
		s.enqueue(webJob{data: data})
	case "compact_start":
		s.enqueue(webJob{data: events.ToolStartData{Seq: e.Seq, ID: e.ToolCallID, Name: e.Name, Label: compactLabel, Args: map[string]any{}}})
	case "tool_end", "compact_end":
		output := []rune(e.Output)
		s.enqueue(webJob{data: events.ToolEndData{ID: e.ToolCallID, Name: e.Name, OK: !e.IsError, Output: string(output[:min(len(output), 4000)]), MS: e.DurationMs}})
	}
}

func (s *WebSink) outputs(data events.OutputsData) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closed {
		s.flushText()
		s.enqueue(webJob{data: data})
	}
}

func (s *WebSink) Drain(ctx context.Context) error {
	s.mu.Lock()
	if !s.closed {
		s.flushText()
		s.closed = true
		close(s.jobs)
	}
	s.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	select {
	case <-s.done:
		return nil
	case <-ctx.Done():
		s.cancel()
		<-s.done
		slog.Warn("drain live events", "err", ctx.Err())
		return nil
	}
}

func (s *WebSink) Show(ctx context.Context, c actions.ConfirmState) error { return s.confirm(ctx, c) }

func (s *WebSink) Update(ctx context.Context, c actions.ConfirmState) error { return s.confirm(ctx, c) }

func (s *WebSink) confirm(ctx context.Context, c actions.ConfirmState) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return errors.New("web sink closed")
	}
	s.flushText()
	ack := make(chan error, 1)
	s.enqueue(webJob{data: events.ConfirmData(c), ack: ack})
	s.mu.Unlock()
	select {
	case err := <-ack:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}
