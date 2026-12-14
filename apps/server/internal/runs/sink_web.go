package runs

import (
	"context"
	"errors"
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
	timer   *time.Timer
	jobs    chan webJob
	done    chan struct{}
	closed  bool
	// 写入协程在关闭 done 前保存首个错误。Drain 在 done 关闭后读取。
	err error
}

type webJob struct {
	data events.Data
	ack  chan error
}

func NewWebSink(pool *db.Pool, tenantID, convID, runID string) *WebSink {
	s := &WebSink{jobs: make(chan webJob, 1024), done: make(chan struct{})}
	go func() {
		defer close(s.done)
		for j := range s.jobs {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			err := db.Tx(ctx, pool, func(tx pgx.Tx) error {
				_, err := events.Emit(ctx, tx, tenantID, convID, &runID, j.data)
				return err
			})
			cancel()
			if s.err == nil {
				s.err = err
			}
			if j.ack != nil {
				j.ack <- err
			}
		}
	}()
	return s
}

func (s *WebSink) flushText() {
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	if s.pending != "" {
		s.jobs <- webJob{data: events.TextData{Delta: s.pending}}
		s.pending = ""
	}
}

func (s *WebSink) Start(context.Context)       {}
func (s *WebSink) Finish(context.Context, End) {}

func (s *WebSink) Event(e agent.Event, describe Describe) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	if e.Type == "text" {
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
		data := events.ToolStartData{ID: e.ToolCallID, Name: e.Name, Label: info.Label, Args: e.Args, Kind: info.Desc.Kind}
		data.Summary = info.Desc.SummaryOf(e.Args)
		s.jobs <- webJob{data: data}
	case "compact_start":
		s.jobs <- webJob{data: events.ToolStartData{ID: e.ToolCallID, Name: e.Name, Label: compactLabel, Args: map[string]any{}}}
	case "tool_end", "compact_end":
		output := []rune(e.Output)
		s.jobs <- webJob{data: events.ToolEndData{ID: e.ToolCallID, Name: e.Name, OK: !e.IsError, Output: string(output[:min(len(output), 4000)]), MS: e.DurationMs}}
	}
}

func (s *WebSink) outputs(data events.OutputsData) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closed {
		s.flushText()
		s.jobs <- webJob{data: data}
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
	select {
	case <-s.done:
		return s.err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *WebSink) Show(ctx context.Context, c actions.ConfirmState) error { return s.confirm(ctx, c) }

func (s *WebSink) Update(ctx context.Context, c actions.ConfirmState) error { return s.confirm(ctx, c) }

func (s *WebSink) confirm(ctx context.Context, c actions.ConfirmState) error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return errors.New("web sink closed")
	}
	s.flushText()
	ack := make(chan error, 1)
	s.jobs <- webJob{data: events.ConfirmData(c), ack: ack}
	s.mu.Unlock()
	select {
	case err := <-ack:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}
