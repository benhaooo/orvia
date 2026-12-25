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
	"orvia/internal/platform/db"
	"orvia/internal/sandbox"
	"orvia/internal/timeline"
)

const (
	// 攒这么久的文字推送一次。
	coalesce = 60 * time.Millisecond
	// 等推送写进数据库的上限。
	pushTimeout = 10 * time.Second
)

// WebSink 把执行过程推送给网页。推送经同一个队列依次写入，网页收到的顺序就是发生的顺序。
type WebSink struct {
	runID string

	mu     sync.Mutex
	text   timeline.Text
	timer  *time.Timer
	tools  map[string]*timeline.Tool
	closed bool

	jobs   chan webJob
	done   chan struct{}
	cancel context.CancelFunc
}

type webJob struct {
	// 为 nil 时不写入，只用来等前面的推送写完。
	push timeline.Push
	ack  chan error
}

func NewWebSink(pool *db.Pool, convID, runID string) *WebSink {
	writer, stop := context.WithCancel(context.Background())
	s := &WebSink{runID: runID, tools: map[string]*timeline.Tool{}, cancel: stop, jobs: make(chan webJob, 1024), done: make(chan struct{})}
	go func() {
		defer close(s.done)
		defer stop()
		for j := range s.jobs {
			if writer.Err() != nil {
				return
			}
			var err error
			if j.push != nil {
				ctx, cancel := context.WithTimeout(writer, pushTimeout)
				err = db.Tx(ctx, pool, func(tx pgx.Tx) error { return timeline.Emit(ctx, tx, convID, &runID, j.push) })
				cancel()
			}
			if err != nil {
				slog.Warn("write push", "run", runID, "err", err)
			}
			if j.ack != nil {
				j.ack <- err
			}
		}
	}()
	return s
}

// enqueue、flushText 和 put 要在持有 mu 时调用。

func (s *WebSink) enqueue(j webJob) {
	select {
	case s.jobs <- j:
	default:
		slog.Warn("push queue is full")
		if j.ack != nil {
			j.ack <- errors.New("push queue is full")
		}
	}
}

func (s *WebSink) flushText() {
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	if s.text.Delta != "" {
		s.enqueue(webJob{push: s.text})
		s.text.Delta = ""
	}
}

func (s *WebSink) put(it timeline.Item) {
	s.flushText()
	s.enqueue(webJob{push: timeline.Put{Item: it}})
}

func (s *WebSink) Start(context.Context) {}

// 网页的结束推送由结束 run 的事务直接写入，这里无需另外交付。
func (s *WebSink) Finish(context.Context, pgx.Tx, End) error { return nil }

func (s *WebSink) Event(e agent.Event, describe Describe) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	switch e.Type {
	case "text":
		if key := timeline.TextKey(s.runID, e.Seq, e.Part); key != s.text.Key {
			s.flushText()
			s.text = timeline.Text{Key: key, RunID: s.runID}
		}
		s.text.Delta += e.Delta
		if s.timer == nil {
			s.timer = time.AfterFunc(coalesce, func() {
				s.mu.Lock()
				defer s.mu.Unlock()
				if !s.closed {
					s.flushText()
				}
			})
		}
	case "tool_start":
		t := timeline.NewTool(s.runID, e.ToolCallID, e.Name, e.Args, describe(e.Name).meta(e.Args))
		s.tools[e.ToolCallID] = t
		s.put(t)
	case "compact_start":
		t := timeline.NewCompaction(s.runID, e.ToolCallID)
		s.tools[e.ToolCallID] = t
		s.put(t)
	case "tool_end", "compact_end":
		if t := s.tools[e.ToolCallID]; t != nil {
			delete(s.tools, e.ToolCallID)
			s.put(t.Finished(!e.IsError, e.Output, e.DurationMs))
		}
	}
}

// Recorded 在一条模型消息存进数据库后调用：推送完整的文字，之前的增量有丢失时由它补全。
func (s *WebSink) Recorded(m agent.Message) {
	if m.Role != agent.RoleAssistant {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	for _, it := range timeline.NewReply(s.runID, m) {
		if _, ok := it.(*timeline.Assistant); ok {
			s.put(it)
		}
	}
}

func (s *WebSink) Outputs(list []sandbox.LiveOutput) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closed {
		s.flushText()
		s.enqueue(webJob{push: timeline.Outputs{Files: list}})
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
	ctx, cancel := context.WithTimeout(ctx, pushTimeout)
	defer cancel()
	select {
	case <-s.done:
		return nil
	case <-ctx.Done():
		s.cancel()
		<-s.done
		slog.Warn("drain pushes", "err", ctx.Err())
		return nil
	}
}

func (s *WebSink) Show(ctx context.Context, c actions.ConfirmState) error {
	return s.write(ctx, timeline.Put{Item: timeline.NewConfirm(s.runID, c)})
}

func (s *WebSink) Update(ctx context.Context, c actions.ConfirmState) error { return s.Show(ctx, c) }

// Flush 等到目前为止的推送都写进数据库。
func (s *WebSink) Flush(ctx context.Context) error { return s.write(ctx, nil) }

func (s *WebSink) write(ctx context.Context, p timeline.Push) error {
	ctx, cancel := context.WithTimeout(ctx, pushTimeout)
	defer cancel()
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return errors.New("web sink closed")
	}
	s.flushText()
	ack := make(chan error, 1)
	s.enqueue(webJob{push: p, ack: ack})
	s.mu.Unlock()
	select {
	case err := <-ack:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}
