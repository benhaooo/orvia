package runs

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"orvia/internal/actions"
	"orvia/internal/agent"
	"orvia/internal/feishu"
)

// 飞书对单条消息卡片的更新频率有限制，按此间隔节流更新可确保稳妥控制在限流阈值内。
const patchInterval = 900 * time.Millisecond

type FeishuSink struct {
	feishu         *feishu.Service
	appID, replyTo string

	mu        sync.Mutex
	cardID    string
	state     feishu.ReplyCardState
	dirty     bool
	lastFlush time.Time
	kick      chan struct{}
	stop      chan struct{}
	loopDone  chan struct{}
	started   bool
	confirms  map[string]string
}

func NewFeishuSink(f *feishu.Service, appID, replyTo string) *FeishuSink {
	return &FeishuSink{
		feishu: f, appID: appID, replyTo: replyTo, state: feishu.ReplyCardState{Streaming: true},
		kick: make(chan struct{}, 1), stop: make(chan struct{}), loopDone: make(chan struct{}), confirms: map[string]string{},
	}
}

func (s *FeishuSink) Start(ctx context.Context) {
	id, err := s.feishu.ReplyCard(ctx, s.appID, s.replyTo, feishu.ReplyCard(s.state))
	if err != nil {
		slog.Warn("could not send the placeholder card", "err", err)
	}
	s.mu.Lock()
	s.cardID, s.lastFlush, s.started = id, time.Now(), true
	s.mu.Unlock()
	go s.loop()
}

func (s *FeishuSink) Event(e agent.Event, describe Describe) {
	s.mu.Lock()
	switch e.Type {
	case "text":
		s.state.Text = e.Text
	case "tool_start":
		s.state.Note = "正在使用：" + describe(e.Name).Label
	case "compact_start":
		s.state.Note = "对话较长，正在" + compactLabel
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

func (s *FeishuSink) flush(ctx context.Context) {
	s.mu.Lock()
	if !s.dirty || s.cardID == "" {
		s.mu.Unlock()
		return
	}
	s.dirty = false
	s.lastFlush = time.Now()
	id, card := s.cardID, feishu.ReplyCard(s.state)
	s.mu.Unlock()
	if err := s.feishu.PatchCard(ctx, s.appID, id, card); err != nil {
		slog.Warn("patch failed", "err", err)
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

func (s *FeishuSink) Finish(ctx context.Context, end End) {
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
	s.state = feishu.ReplyCardState{Text: text, Error: end.Error != "" && !end.Aborted}
	s.dirty = true
	id := s.cardID
	s.mu.Unlock()
	if id == "" {
		if _, err := s.feishu.ReplyCard(ctx, s.appID, s.replyTo, feishu.ReplyCard(s.state)); err != nil {
			slog.Warn("reply", "err", err)
		}
	} else {
		s.flush(ctx)
	}
	for _, f := range end.Files {
		if err := s.feishu.ReplyFile(ctx, s.appID, s.replyTo, f.Name, f.Data); err != nil {
			slog.Warn("send file", "file", f.Name, "err", err)
			msg := "文件「" + f.Name + "」没能发出来，可以在网页的对话里下载。"
			_, _ = s.feishu.ReplyCard(ctx, s.appID, s.replyTo, feishu.ReplyCard(feishu.ReplyCardState{Text: msg, Error: true}))
		}
	}
}

func (s *FeishuSink) Show(ctx context.Context, c actions.ConfirmState) error {
	id, err := s.feishu.ReplyCard(ctx, s.appID, s.replyTo, feishu.ConfirmCard(feishu.ConfirmState(c)))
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
	if err := s.feishu.PatchCard(ctx, s.appID, id, feishu.ConfirmCard(feishu.ConfirmState(c))); err != nil {
		slog.Warn("patch confirmation", "err", err)
	}
	return nil
}
