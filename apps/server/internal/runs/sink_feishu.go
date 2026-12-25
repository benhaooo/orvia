package runs

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"orvia/internal/actions"
	"orvia/internal/agent"
	"orvia/internal/feishu"
	"orvia/internal/timeline"
)

// 飞书对单条消息卡片的更新频率有限制，按此间隔节流更新可确保稳妥控制在限流阈值内。
const patchInterval = 900 * time.Millisecond

// 占位卡片发送失败后，在之后的刷新中最多再试这么多次（含第一次）。
const placeholderTries = 3

type FeishuSink struct {
	feishu         feishuSender
	jobs           Jobs
	runID, replyTo string
	// 发卡片用的应用。卡片只能由发出它的应用更新，所以写进交付任务，到时核对。
	appID string

	mu        sync.Mutex
	cardID    string
	tries     int
	state     feishu.ReplyCardState
	dirty     bool
	lastFlush time.Time
	kick      chan struct{}
	stop      chan struct{}
	loopDone  chan struct{}
	started   bool
	confirms  map[string]string
}

func NewFeishuSink(f feishuSender, jobs Jobs, runID, replyTo string) *FeishuSink {
	return &FeishuSink{
		feishu: f, jobs: jobs, runID: runID, replyTo: replyTo, appID: f.AppID(), state: feishu.ReplyCardState{Streaming: true},
		kick: make(chan struct{}, 1), stop: make(chan struct{}), loopDone: make(chan struct{}), confirms: map[string]string{},
	}
}

func (s *FeishuSink) Start(ctx context.Context) {
	s.placeholder(ctx)
	s.mu.Lock()
	s.lastFlush, s.started = time.Now(), true
	s.mu.Unlock()
	go s.loop()
}

// placeholder 用当前内容发出占位卡片。每次尝试用同一个 uuid：上次超时但其实已发出时，这次由飞书去重，不会多出一张卡片。
func (s *FeishuSink) placeholder(ctx context.Context) {
	s.mu.Lock()
	s.tries++
	card := feishu.ReplyCard(s.state)
	s.mu.Unlock()
	id, err := s.feishu.ReplyCard(ctx, s.replyTo, card, msgUUID(s.runID, "card"))
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil || id == "" {
		slog.Warn("could not send the placeholder card", "run", s.runID, "err", err)
		s.dirty = true
		return
	}
	s.cardID = id
}

func (s *FeishuSink) Event(e agent.Event, describe Describe) {
	s.mu.Lock()
	switch e.Type {
	case "text":
		s.state.Text = e.Text
	case "tool_start":
		s.state.Note = "正在使用：" + describe(e.Name).Label
	case "compact_start":
		s.state.Note = "对话较长，正在" + timeline.CompactLabel
	case "tool_end", "compact_end":
		s.state.Note = ""
	default:
		s.mu.Unlock()
		return
	}
	s.dirty = true
	s.mu.Unlock()
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

// 后台刷新循环每个间隔最多更新一次卡片；所有更新串行发出，避免旧状态后到覆盖新状态。
func (s *FeishuSink) loop() {
	defer close(s.loopDone)
	for {
		select {
		case <-s.stop:
			return
		case <-s.kick:
		}
		s.mu.Lock()
		delay := patchInterval - time.Since(s.lastFlush)
		s.mu.Unlock()
		if delay > 0 {
			select {
			case <-s.stop:
				return
			case <-time.After(delay):
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		s.flush(ctx)
		cancel()
	}
}

// 失败时保留 dirty，下一个事件到来时再刷新。
func (s *FeishuSink) flush(ctx context.Context) {
	s.mu.Lock()
	if !s.dirty || (s.cardID == "" && s.tries >= placeholderTries) {
		s.mu.Unlock()
		return
	}
	s.dirty = false
	s.lastFlush = time.Now()
	id, card := s.cardID, feishu.ReplyCard(s.state)
	s.mu.Unlock()
	if id == "" {
		s.placeholder(ctx)
		return
	}
	if err := s.feishu.PatchCard(ctx, id, card); err != nil {
		slog.Warn("patch failed", "err", err)
		s.mu.Lock()
		s.dirty = true
		s.mu.Unlock()
	}
}

func (s *FeishuSink) Drain(ctx context.Context) error {
	s.mu.Lock()
	started := s.started
	s.started = false
	s.mu.Unlock()
	if started {
		close(s.stop)
		select {
		case <-s.loopDone:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}

// Finish 在 Drain 之后调用：刷新循环已停，交付任务改卡片时不会被晚到的流式更新覆盖。
func (s *FeishuSink) Finish(ctx context.Context, tx pgx.Tx, end End) error {
	text := end.Text
	switch {
	case end.Aborted && text == "":
		text = "已停止。"
	case !end.Aborted && text == "" && end.Error != "":
		text = end.Error
	case !end.Aborted && text == "":
		text = "（没有回复内容）"
	}
	s.mu.Lock()
	id := s.cardID
	s.mu.Unlock()
	_, err := s.jobs.InsertTx(ctx, tx, FeishuReplyArgs{
		RunID: s.runID, AppID: s.appID, ReplyTo: s.replyTo, CardID: id,
		Text: text, Error: end.Error != "" && !end.Aborted, Files: deliveryFiles(end.Files),
	}, nil)
	return err
}

func (s *FeishuSink) Show(ctx context.Context, c actions.ConfirmState) error {
	id, err := s.feishu.ReplyCard(ctx, s.replyTo, feishu.ConfirmCard(feishu.ConfirmState(c)), "")
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.confirms[c.ActionID] = id
	s.mu.Unlock()
	return nil
}

func (s *FeishuSink) Update(ctx context.Context, c actions.ConfirmState) error {
	s.mu.Lock()
	id := s.confirms[c.ActionID]
	s.mu.Unlock()
	if id == "" {
		return nil
	}
	if err := s.feishu.PatchCard(ctx, id, feishu.ConfirmCard(feishu.ConfirmState(c))); err != nil {
		slog.Warn("patch confirmation", "err", err)
	}
	return nil
}
