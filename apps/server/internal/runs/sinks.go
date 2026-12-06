package runs

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"time"

	"orvia/internal/agent"
	"orvia/internal/events"
	"orvia/internal/feishu"
	"orvia/internal/platform/db"
	"orvia/internal/sandbox"
	"orvia/internal/tasks"
)

// End is how a run finished, as its sinks report it.
type End struct {
	Text    string
	Error   string
	Aborted bool
	Usage   *agent.RunUsage
	// Files the agent delivered from its sandbox.
	Files []sandbox.File
}

// Sink is where a run's progress and answer go: a Feishu card that gets patched, the web event stream, or both.
// It also shows confirmations and keeps them up to date.
type Sink interface {
	Start(ctx context.Context)
	Event(e agent.Event, label func(string) string)
	Finish(ctx context.Context, end End)
	Show(ctx context.Context, s feishu.ConfirmState) error
	Update(ctx context.Context, s feishu.ConfirmState) error
}

// coalesce: text pieces arriving within this window become one event (fewer rows, same result).
const coalesce = 60 * time.Millisecond

// WebSink emits UI events for the web: stored for replay, announced to live viewers. Events are written in order by
// one goroutine.
type WebSink struct {
	pool                    *db.Pool
	tenantID, convID, runID string

	mu      sync.Mutex
	pending string
	timer   *time.Timer
	jobs    chan webJob
	done    chan struct{}
	closed  bool
}

type webJob struct {
	typ  string
	data any
	ack  chan struct{}
}

func NewWebSink(pool *db.Pool, tenantID, convID, runID string) *WebSink {
	s := &WebSink{pool: pool, tenantID: tenantID, convID: convID, runID: runID, jobs: make(chan webJob, 1024), done: make(chan struct{})}
	go func() {
		defer close(s.done)
		for j := range s.jobs {
			if _, err := events.Emit(context.Background(), s.pool, s.tenantID, s.convID, &s.runID, j.typ, j.data); err != nil {
				slog.Warn("web event", "type", j.typ, "err", err)
			}
			if j.ack != nil {
				close(j.ack)
			}
		}
	}()
	return s
}

// emit queues an event; call with mu held.
func (s *WebSink) emit(typ string, data any, wait bool) chan struct{} {
	if s.closed {
		return nil
	}
	var ack chan struct{}
	if wait {
		ack = make(chan struct{})
	}
	s.jobs <- webJob{typ, data, ack}
	return ack
}

func (s *WebSink) flushText() {
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	if s.pending == "" {
		return
	}
	s.emit("text", map[string]string{"delta": s.pending}, false)
	s.pending = ""
}

func (s *WebSink) Start(ctx context.Context) {
	s.mu.Lock()
	ack := s.emit("run_start", map[string]any{}, true)
	s.mu.Unlock()
	wait(ctx, ack)
}

func (s *WebSink) Event(e agent.Event, label func(string) string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e.Type == "text" {
		s.pending += e.Delta
		if s.timer == nil {
			s.timer = time.AfterFunc(coalesce, func() {
				s.mu.Lock()
				defer s.mu.Unlock()
				s.flushText()
			})
		}
		return
	}
	s.flushText()
	switch e.Type {
	case "tool_start":
		s.emit("tool_start", map[string]any{"id": e.ToolCallID, "name": e.Name, "label": label(e.Name), "args": e.Args}, false)
	case "tool_end":
		output := []rune(e.Output)
		s.emit("tool_end", map[string]any{"id": e.ToolCallID, "name": e.Name, "ok": !e.IsError, "output": string(output[:min(len(output), 4000)]), "ms": e.DurationMs}, false)
	case "compact_start":
		// Shown like a step: the conversation is being summarized.
		s.emit("tool_start", map[string]any{"id": e.ToolCallID, "name": e.Name, "label": compactLabel, "args": map[string]any{}}, false)
	case "compact_end":
		s.emit("tool_end", map[string]any{"id": e.ToolCallID, "name": e.Name, "ok": !e.IsError, "output": e.Output, "ms": e.DurationMs}, false)
	}
}

const compactLabel = "整理上下文"

func (s *WebSink) Finish(ctx context.Context, end End) {
	s.mu.Lock()
	s.flushText()
	data := map[string]any{"aborted": end.Aborted}
	if end.Error != "" && !end.Aborted {
		data["error"] = end.Error
	}
	if end.Usage != nil {
		data["usage"] = end.Usage
	}
	if len(end.Files) > 0 {
		s.emit("files", map[string]any{"files": end.Files}, false)
	}
	s.emit("run_end", data, false)
	s.closed = true
	close(s.jobs)
	s.mu.Unlock()
	wait(ctx, s.done)
}

func (s *WebSink) Show(ctx context.Context, c feishu.ConfirmState) error   { return s.confirm(ctx, c) }
func (s *WebSink) Update(ctx context.Context, c feishu.ConfirmState) error { return s.confirm(ctx, c) }

func (s *WebSink) confirm(ctx context.Context, c feishu.ConfirmState) error {
	s.mu.Lock()
	s.flushText()
	ack := s.emit("confirm", c, true)
	s.mu.Unlock()
	wait(ctx, ack)
	return nil
}

func wait(ctx context.Context, ch chan struct{}) {
	if ch == nil {
		return
	}
	select {
	case <-ch:
	case <-ctx.Done():
	case <-time.After(10 * time.Second):
	}
}

// patchInterval: Feishu limits how often one message can be updated; one patch per interval is well within it.
const patchInterval = 900 * time.Millisecond

// FeishuSink replies with one card, then patches it as the text grows. Confirmations are separate cards under the
// same message.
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
	return &FeishuSink{feishu: f, appID: appID, replyTo: replyTo, state: feishu.ReplyCardState{Streaming: true},
		kick: make(chan struct{}, 1), stop: make(chan struct{}), loopDone: make(chan struct{}), confirms: map[string]string{}}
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

func (s *FeishuSink) Event(e agent.Event, label func(string) string) {
	s.mu.Lock()
	switch e.Type {
	case "text":
		s.state.Text = e.Text
	case "tool_start":
		s.state.Note = "正在使用：" + label(e.Name)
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

// loop patches at most once per interval; patches are serialized so an older state never lands after a newer one.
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
		s.flush(context.Background())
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

func (s *FeishuSink) Finish(ctx context.Context, end End) {
	s.mu.Lock()
	started := s.started
	s.started = false
	s.mu.Unlock()
	if started {
		close(s.stop)
		<-s.loopDone
	}
	text := end.Text
	switch {
	case end.Aborted && text == "":
		text = "已停止。"
	case !end.Aborted && text == "" && end.Error != "":
		text = "这次没能完成，请稍后再试。"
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
			msg := "文件「" + f.Name + "」没能发出来（" + err.Error() + "），可以在网页的对话里下载。"
			_, _ = s.feishu.ReplyCard(ctx, s.appID, s.replyTo, feishu.ReplyCard(feishu.ReplyCardState{Text: msg, Error: true}))
		}
	}
}

func (s *FeishuSink) Show(ctx context.Context, c feishu.ConfirmState) error {
	id, err := s.feishu.ReplyCard(ctx, s.appID, s.replyTo, feishu.ConfirmCard(c))
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.confirms[c.ActionID] = id
	s.mu.Unlock()
	return nil
}

func (s *FeishuSink) Update(ctx context.Context, c feishu.ConfirmState) error {
	s.mu.Lock()
	id := s.confirms[c.ActionID]
	s.mu.Unlock()
	if id == "" {
		return nil
	}
	if err := s.feishu.PatchCard(ctx, s.appID, id, feishu.ConfirmCard(c)); err != nil {
		slog.Warn("patch confirmation", "err", err)
	}
	return nil
}

// TeeSink sends everything to several sinks: a Feishu conversation is also watched live on the web.
type TeeSink []Sink

func (t TeeSink) Start(ctx context.Context) {
	var wg sync.WaitGroup
	for _, s := range t {
		wg.Add(1)
		go func() { defer wg.Done(); s.Start(ctx) }()
	}
	wg.Wait()
}

func (t TeeSink) Event(e agent.Event, label func(string) string) {
	for _, s := range t {
		s.Event(e, label)
	}
}

func (t TeeSink) Finish(ctx context.Context, end End) {
	var wg sync.WaitGroup
	for _, s := range t {
		wg.Add(1)
		go func() { defer wg.Done(); s.Finish(ctx, end) }()
	}
	wg.Wait()
}

func (t TeeSink) Show(ctx context.Context, c feishu.ConfirmState) error {
	for _, s := range t {
		_ = s.Show(ctx, c)
	}
	return nil
}

func (t TeeSink) Update(ctx context.Context, c feishu.ConfirmState) error {
	for _, s := range t {
		_ = s.Update(ctx, c)
	}
	return nil
}

// ScheduledSink is a scheduled run: progress goes to the task's web conversation (its history), and the final
// answer is sent to the task's Feishu target. A failure is reported to the owner only, never to a group.
type ScheduledSink struct {
	Web         *WebSink
	Feishu      *feishu.Service
	Name        string
	Target      tasks.Target
	OwnerOpenID string
	OwnerName   string
	OnDone      func(ok bool)
}

func (s *ScheduledSink) Start(ctx context.Context) { s.Web.Start(ctx) }
func (s *ScheduledSink) Event(e agent.Event, label func(string) string) {
	s.Web.Event(e, label)
}
func (s *ScheduledSink) Show(ctx context.Context, c feishu.ConfirmState) error {
	return s.Web.Show(ctx, c)
}
func (s *ScheduledSink) Update(ctx context.Context, c feishu.ConfirmState) error {
	return s.Web.Update(ctx, c)
}

func (s *ScheduledSink) Finish(ctx context.Context, end End) {
	s.Web.Finish(ctx, end)
	ok := end.Error == "" && !end.Aborted && strings.TrimSpace(end.Text) != ""
	why := end.Error
	if why == "" {
		why = "没有得到结果"
		if end.Aborted {
			why = "已停止"
		}
	}
	t := s.Target
	deliveryFailed := false
	if ok {
		footer := "可以在网页的「定时任务」里暂停或删除"
		toType := "open_id"
		if t.Type == "feishu_chat" {
			footer = "由 " + s.OwnerName + " 创建的定时任务 · 以 " + s.OwnerName + " 的权限运行"
			toType = "chat_id"
		}
		where := "飞书"
		if t.Type == "feishu_chat" {
			where = "群「" + t.Label + "」"
		}
		if _, err := s.Feishu.Send(ctx, t.AppID, toType, t.ID, "interactive", feishu.TaskResultCard(s.Name, end.Text, footer, false)); err != nil {
			ok, deliveryFailed = false, true
			why = "结果没能发到" + where + "：" + err.Error()
			slog.Warn("deliver task result", "task", s.Name, "err", err)
		}
		for _, f := range end.Files {
			if !ok {
				break
			}
			if err := s.Feishu.SendFile(ctx, t.AppID, toType, t.ID, f.Name, f.Data); err != nil {
				ok, deliveryFailed = false, true
				why = "文件「" + f.Name + "」没能发到" + where + "：" + err.Error()
				slog.Warn("deliver task file", "task", s.Name, "err", err)
			}
		}
	}
	// Failures go to the owner only, never to a group (and not again to the owner when delivering to them failed).
	if !ok && !end.Aborted && s.OwnerOpenID != "" && !(t.Type == "feishu_user" && t.ID == s.OwnerOpenID && deliveryFailed) {
		if _, err := s.Feishu.Send(ctx, t.AppID, "open_id", s.OwnerOpenID, "interactive",
			feishu.TaskResultCard(s.Name, why, "可以在网页的「定时任务」里查看运行记录", true)); err != nil {
			slog.Warn("notify task owner", "task", s.Name, "err", err)
		}
	}
	s.OnDone(ok)
}
