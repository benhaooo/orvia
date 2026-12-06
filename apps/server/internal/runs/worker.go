package runs

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/riverqueue/river"

	"orvia/internal/actions"
	"orvia/internal/agent"
	"orvia/internal/connectors"
	"orvia/internal/feishu"
	"orvia/internal/platform/config"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
	"orvia/internal/platform/notify"
	"orvia/internal/platform/queue"
	"orvia/internal/sandbox"
	"orvia/internal/tasks"
	"orvia/internal/tools"
)

// unattended runs (scheduled tasks) can't answer confirmations or manage schedules; delivery is done by the system.
var unattendedExcluded = map[string]bool{"send_message": true, "create_scheduled_task": true, "manage_scheduled_task": true}

// Worker executes queued runs. Runs of the same conversation go one at a time (advisory lock), and a message
// waiting for its turn holds no worker; different conversations run in parallel.
type Worker struct {
	river.WorkerDefaults[queue.RunArgs]

	Pool       *db.Pool
	LLM        config.LLM
	Notify     *notify.Hub
	Feishu     *feishu.Service
	Auth       *feishu.UserAuth
	Actions    *actions.Service
	Tasks      *tasks.Service
	Connectors *connectors.Service
	Sandbox    *sandbox.Service

	q       *query.Queries
	mu      sync.Mutex
	running map[string]context.CancelFunc
}

// Listen makes stop requests (published by any gateway) reach runs in this process.
func (w *Worker) Listen() {
	w.q = query.New(w.Pool)
	w.running = map[string]context.CancelFunc{}
	w.Notify.Subscribe(notify.Abort, func(runID string) {
		w.mu.Lock()
		cancel := w.running[runID]
		w.mu.Unlock()
		if cancel != nil {
			cancel()
		}
	})
}

func (w *Worker) Timeout(*river.Job[queue.RunArgs]) time.Duration { return queue.RunTimeout }

type run struct {
	query.RunRow
	Source Source
}

func (w *Worker) load(ctx context.Context, id string) (*run, error) {
	row, err := w.q.Run(ctx, id)
	if err != nil {
		return nil, err
	}
	r := &run{RunRow: row}
	_ = json.Unmarshal(row.Source, &r.Source)
	return r, nil
}

// waitForTurn is how soon a message whose conversation is busy looks again. It holds no worker meanwhile.
const waitForTurn = 3 * time.Second

func (w *Worker) Work(ctx context.Context, job *river.Job[queue.RunArgs]) error {
	pending, err := w.load(ctx, job.Args.RunID)
	if db.NoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	conn, err := w.Pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	lock := query.New(conn)
	got, err := lock.TryLockConversation(ctx, pending.ConversationID)
	if err != nil {
		return err
	}
	if !got {
		return river.JobSnooze(waitForTurn)
	}
	defer lock.UnlockConversation(context.WithoutCancel(ctx), pending.ConversationID)

	// Not necessarily this job's run: a conversation's messages are answered oldest first, and an earlier job may
	// already have taken this one into its reply. Every message has a job, so every queued one is reached.
	for range 10 {
		id, err := w.q.NextConversationRun(ctx, pending.ConversationID)
		if db.NoRows(err) {
			return nil
		}
		if err != nil {
			return err
		}
		r, err := w.load(ctx, id)
		if err != nil {
			return err
		}
		if r.Status == "running" {
			w.interrupted(ctx, r)
			continue
		}
		w.execute(ctx, r)
		return nil
	}
	return nil
}

// merge takes the same person's queued messages in the conversation into lead, the run going on: they are
// answered by it instead of one by one. The web moves them to where the run picked them up; in Feishu they get an
// emoji reply. Scheduled runs take nothing in.
func (w *Worker) merge(ctx context.Context, lead *run) []*run {
	if lead.UserID == nil || lead.Source.Type == "scheduled" {
		return nil
	}
	rows, err := w.q.MergeQueuedRuns(ctx, query.MergeQueuedRunsParams{LeadID: &lead.ID, ConversationID: lead.ConversationID, UserID: lead.UserID})
	if err != nil {
		slog.Warn("merge queued messages", "run", lead.ID, "err", err)
		return nil
	}
	slices.SortFunc(rows, func(a, b query.MergeQueuedRunsRow) int { return a.CreatedAt.Compare(b.CreatedAt) })
	out := make([]*run, 0, len(rows))
	for _, row := range rows {
		m := &run{RunRow: query.RunRow{ID: row.ID, TenantID: lead.TenantID, ConversationID: lead.ConversationID, AgentID: lead.AgentID,
			UserID: lead.UserID, Status: "merged", Prompt: row.Prompt, Source: row.Source}}
		_ = json.Unmarshal(row.Source, &m.Source)
		w.webEvent(ctx, m, "run_merged", map[string]any{"into": lead.ID})
		if m.Source.Type == "feishu" && m.Source.MessageID != "" {
			rctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			if err := w.Feishu.React(rctx, m.Source.AppID, m.Source.MessageID, receivedEmoji); err != nil {
				slog.Debug("react", "run", m.ID, "err", err)
			}
			cancel()
		}
		out = append(out, m)
	}
	return out
}

// receivedEmoji is the Feishu emoji reply on a message taken into the reply going on.
const receivedEmoji = "OK"

type taskInfo struct {
	task        *tasks.Task
	ownerName   string
	ownerOpenID string
	target      string
}

func (w *Worker) execute(jobCtx context.Context, r *run) {
	started := time.Now()
	bg := context.WithoutCancel(jobCtx)
	ctx, cancel := context.WithCancel(jobCtx)
	defer cancel()
	w.mu.Lock()
	w.running[r.ID] = cancel
	w.mu.Unlock()
	defer func() {
		w.mu.Lock()
		delete(w.running, r.ID)
		w.mu.Unlock()
	}()

	failed := func(err error) {
		slog.Error("run failed", "run", r.ID, "err", err)
		msg := err.Error()
		_ = w.q.FailRun(bg, query.FailRunParams{ID: r.ID, Error: &msg})
		w.activity(bg, r, map[string]any{"type": "done", "status": "failed"})
	}

	conv, err := w.q.Conversation(ctx, r.ConversationID)
	if err != nil {
		failed(err)
		return
	}
	kind, externalID := conv.Kind, conv.ExternalID
	ag, err := w.q.AgentByID(ctx, r.AgentID)
	if err != nil {
		failed(err)
		return
	}
	systemPrompt := ag.SystemPrompt
	var toolNames []string
	_ = json.Unmarshal(ag.Tools, &toolNames)
	var model *agent.ModelConfig
	if len(ag.Model) > 0 && string(ag.Model) != "null" {
		_ = json.Unmarshal(ag.Model, &model)
	}
	if err := w.q.StartRun(ctx, r.ID); err != nil {
		failed(err)
		return
	}

	var task *taskInfo
	if r.Source.Type == "scheduled" {
		task = w.taskInfo(ctx, r.Source.TaskID)
	}
	sink := w.sinkFor(r, task)
	if task != nil {
		// The task's history shows what was asked each time.
		w.webEvent(bg, r, "user", map[string]any{"text": r.Prompt, "name": task.ownerName, "userId": r.UserID, "via": "scheduled"})
	}
	sink.Start(ctx)

	finishFailed := func(err error) {
		failed(err)
		sink.Finish(bg, End{Error: "服务出了点问题，请稍后再试。"})
	}
	defer func() {
		if p := recover(); p != nil {
			finishFailed(fmt.Errorf("panic: %v", p))
		}
	}()

	if w.LLM.APIKey == "" {
		finishFailed(fmt.Errorf("LLM_API_KEY is not set"))
		return
	}
	cfg := agent.ModelConfig{API: w.LLM.API, Provider: w.LLM.Provider, Model: w.LLM.Model, BaseURL: w.LLM.BaseURL, Vision: w.LLM.Vision,
		ContextWindow: w.LLM.ContextWindow, CompactLimit: w.LLM.CompactLimit}
	if model != nil && model.Model != "" {
		cfg = *model
	}
	llm, err := agent.NewModel(cfg, w.LLM.APIKey, w.LLM.MaxTokens)
	if err != nil {
		finishFailed(err)
		return
	}

	history, seq, err := w.history(ctx, r.ConversationID)
	if err != nil {
		finishFailed(err)
		return
	}
	userName, identity := w.requester(ctx, r)
	w.activity(bg, r, map[string]any{"type": "run", "userName": userName, "entry": EntryOf(r.Source.Type, kind)})

	if task != nil {
		var kept []string
		for _, n := range toolNames {
			if !unattendedExcluded[n] {
				kept = append(kept, n)
			}
		}
		toolNames = kept
	}
	tc := &tools.Context{TenantID: r.TenantID, RunID: r.ID, AgentID: r.AgentID, ConversationID: r.ConversationID, Kind: kind,
		UserName: userName, Feishu: identity, Confirm: sink}
	if r.UserID != nil {
		tc.UserID = *r.UserID
	}
	if kind != "web" && externalID != nil {
		tc.FeishuChatID = *externalID
	}
	deps := &tools.Deps{Pool: w.Pool, Feishu: w.Feishu, Auth: w.Auth, Actions: w.Actions, Tasks: w.Tasks}
	toolset := tools.Build(toolNames, tc, deps)
	// Connector tools (MCP) this person may use; their sessions close when the run ends.
	conn := w.Connectors.ForRun(ctx, tc, toolNames, task != nil, deps)
	defer conn.Close()
	toolset = append(toolset, conn.Tools...)
	// The computer: a sandbox for this conversation, opened when the model first uses it.
	info := sandbox.RunInfo{TenantID: r.TenantID, ConversationID: r.ConversationID, RunID: r.ID, UserID: tc.UserID, Vision: cfg.Vision,
		OnOutputs: func(list []sandbox.LiveOutput) { w.webEvent(bg, r, "outputs", map[string]any{"files": list}) }}
	if tc.Feishu != nil {
		info.SaveToDrive = func(ctx context.Context, name string, data []byte) (string, error) {
			return tools.AsUser(ctx, tc, deps, func(token string) (string, error) {
				return w.Feishu.SaveToDrive(ctx, tc.Feishu.AppID, token, name, data)
			})
		}
	}
	box := w.Sandbox.ForRun(ctx, info, slices.Contains(toolNames, tools.Computer), agentSkills(ag.Skills), sandbox.ParseComputer(ag.Computer))
	toolset = append(toolset, box.Tools...)
	labels := w.Connectors.Labels(ctx, r.TenantID)
	label := func(name string) string {
		if l, ok := labels[name]; ok {
			return l
		}
		if l, ok := sandbox.Labels[name]; ok {
			return l
		}
		return tools.Label(name)
	}

	var taskCtx *TaskContext
	if task != nil {
		taskCtx = &TaskContext{Name: task.task.Name, Target: task.target}
	}
	// say is one message as the model reads it: when, who (a group has many speakers), and the files that came with it.
	say := func(m *run) string {
		text := m.Prompt
		if kind == "feishu_group" {
			text = userName + "：" + text
		}
		return Stamp(time.Now()) + text + w.attachments(ctx, m, box)
	}
	prompt := say(r)
	// What the same person sent while waiting is answered together with it.
	for _, m := range w.merge(ctx, r) {
		prompt += "\n\n" + say(m)
	}

	res := agent.Run(ctx, agent.RunOptions{
		MaxTurns: int(ag.MaxTurns),
		Model:    llm,
		System:   systemPrompt + conn.Prompt + box.Prompt + RunContext(kind, userName, taskCtx),
		Tools:    toolset,
		History:  modelHistory(history, cfg.Vision),
		Seq:      seq,
		Room:     agent.Room{Window: cfg.Window(), MaxOutput: w.LLM.MaxTokens, Limit: cfg.CompactLimit},
		Prompt:   prompt,
		// What they send while it works joins at the next step.
		Inbox: func() []string {
			var more []string
			for _, m := range w.merge(ctx, r) {
				more = append(more, say(m))
			}
			return more
		},
		OnEvent: func(e agent.Event) {
			sink.Event(e, label)
			if e.Type == "tool_end" {
				w.activity(bg, r, map[string]any{"type": "tool", "tool": e.Name, "ok": !e.IsError, "ms": e.DurationMs})
				args, _ := json.Marshal(e.Args)
				output := []rune(e.Output)
				out := string(output[:min(len(output), 20_000)])
				ms := int32(e.DurationMs)
				if err := w.q.InsertAudit(bg, query.InsertAuditParams{TenantID: r.TenantID, RunID: &r.ID, UserID: r.UserID, AgentID: &r.AgentID,
					Tool: e.Name, Args: args, Output: &out, IsError: e.IsError, DurationMs: &ms}); err != nil {
					slog.Warn("audit", "err", err)
				}
			}
		},
		OnMessage: func(m agent.Message) {
			var userID *string
			if m.Role == agent.RoleUser {
				userID = r.UserID
			}
			data, _ := json.Marshal(m.Stored())
			if err := w.q.InsertMessage(bg, query.InsertMessageParams{TenantID: r.TenantID, ConversationID: r.ConversationID, RunID: &r.ID,
				Seq: int32(m.Seq), Role: m.Role, UserID: userID, Data: data}); err != nil {
				slog.Error("save message", "run", r.ID, "err", err)
			}
		},
		OnRewrite: func(m agent.Message) {
			data, _ := json.Marshal(m.Stored())
			if err := w.q.UpdateMessageData(bg, query.UpdateMessageDataParams{ConversationID: r.ConversationID, Seq: int32(m.Seq), Data: data}); err != nil {
				slog.Error("update message", "run", r.ID, "seq", m.Seq, "err", err)
			}
		},
	})

	status := "succeeded"
	switch {
	case res.Aborted:
		status = "aborted"
	case res.Error != "":
		status = "failed"
		slog.Error("run model error", "run", r.ID, "err", res.Error)
	}
	// Collecting the files is bounded: a stuck sandbox must not keep the conversation locked.
	fctx, fcancel := context.WithTimeout(bg, 2*time.Minute)
	files := box.Finish(fctx, status == "succeeded")
	fcancel()
	end := End{Text: res.Text, Aborted: res.Aborted, Usage: &res.Usage, Files: files}
	if res.Error != "" {
		end.Error = "模型调用失败，请稍后再试。"
	}
	sink.Finish(bg, end)
	var errMsg *string
	if res.Error != "" {
		errMsg = &res.Error
	}
	usage, _ := json.Marshal(res.Usage)
	if err := w.q.FinishRun(bg, query.FinishRunParams{ID: r.ID, Status: status, Error: errMsg, Usage: usage}); err != nil {
		slog.Error("finish run", "run", r.ID, "err", err)
	}
	_ = w.q.TouchConversation(bg, r.ConversationID)
	w.activity(bg, r, map[string]any{"type": "done", "status": status})
	slog.Info("run finished", "run", r.ID, "status", status, "ms", time.Since(started).Milliseconds(), "tokens", res.Usage.TotalTokens)
}

// attachments puts the files the employee sent into the sandbox and tells the model where they are.
func (w *Worker) attachments(ctx context.Context, r *run, box *sandbox.Run) string {
	if len(r.Source.Attachments) == 0 && len(r.Source.Uploads) == 0 {
		return ""
	}
	if !box.Active() {
		return "\n\n（员工发来了文件，但这个智能体没有开启「电脑」，打不开文件。请告诉员工。）"
	}
	var b strings.Builder
	if len(r.Source.Uploads) > 0 {
		paths, err := box.UseInputs(ctx, r.Source.Uploads)
		if err != nil {
			slog.Warn("uploads", "run", r.ID, "err", err)
			b.WriteString("\n- （附件没能放进电脑：" + err.Error() + "）")
		}
		for _, p := range paths {
			b.WriteString("\n- " + p)
		}
	}
	for _, a := range r.Source.Attachments {
		name, data, err := w.Feishu.Download(ctx, r.Source.AppID, r.Source.MessageID, a)
		if err == nil {
			var p string
			if p, err = box.AddInput(ctx, name, data); err == nil {
				b.WriteString("\n- " + p)
				continue
			}
		}
		slog.Warn("attachment", "run", r.ID, "err", err)
		b.WriteString("\n- （一个附件没能取到：" + err.Error() + "）")
	}
	return "\n\n附件：" + b.String()
}

func (w *Worker) history(ctx context.Context, convID string) ([]agent.Message, int, error) {
	// Only what a run continues from: the latest compaction, the messages it kept, and everything since.
	from := 0
	if row, err := w.q.LatestCompaction(ctx, convID); err == nil {
		var m agent.Message
		if err := json.Unmarshal(row.Data, &m); err != nil {
			return nil, 0, err
		}
		from = int(row.Seq)
		if m.KeepFrom > 0 {
			from = m.KeepFrom
		}
	} else if !db.NoRows(err) {
		return nil, 0, err
	}
	rows, err := w.q.ConversationMessagesFrom(ctx, query.ConversationMessagesFromParams{ConversationID: convID, FromSeq: int32(from)})
	if err != nil {
		return nil, 0, err
	}
	out := make([]agent.Message, 0, len(rows))
	seq := 0
	for _, r := range rows {
		var m agent.Message
		if err := json.Unmarshal(r.Data, &m); err != nil {
			return nil, 0, err
		}
		m.Seq = int(r.Seq)
		out = append(out, m)
		seq = int(r.Seq)
	}
	return agent.LoadHistory(out), seq, nil
}

// interrupted: the worker died mid-run and the queue handed the job out again. Its messages are saved; tell the
// user rather than run it twice.
func (w *Worker) interrupted(ctx context.Context, r *run) {
	msg := "interrupted"
	_ = w.q.FailRun(ctx, query.FailRunParams{ID: r.ID, Error: &msg})
	w.sinkFor(r, nil).Finish(ctx, End{Error: "处理到一半服务重启了，请再发一次。"})
}

// requester is the name of whoever started the run, and their Feishu identity if they have one (web users sign in
// with Feishu).
func (w *Worker) requester(ctx context.Context, r *run) (string, *tools.Identity) {
	if r.UserID == nil {
		return "未知用户", nil
	}
	name, err := w.q.UserName(ctx, *r.UserID)
	if err != nil {
		name = "未知用户"
	}
	appID := r.Source.AppID
	if r.Source.Type != "feishu" {
		appID, _ = w.q.FirstFeishuAppID(ctx, r.TenantID)
	}
	if appID == "" {
		return name, nil
	}
	ident, err := w.q.IdentityOfUser(ctx, query.IdentityOfUserParams{UserID: *r.UserID, AppID: appID})
	if err != nil {
		return name, nil
	}
	return name, &tools.Identity{AppID: appID, OpenID: ident.ExternalID}
}

// sinkFor: web runs reply on the web; Feishu runs reply in Feishu and are mirrored to the web; scheduled runs
// deliver their result to Feishu.
func (w *Worker) sinkFor(r *run, task *taskInfo) Sink {
	web := NewWebSink(w.Pool, r.TenantID, r.ConversationID, r.ID)
	switch {
	case r.Source.Type == "feishu":
		return TeeSink{NewFeishuSink(w.Feishu, r.Source.AppID, r.Source.MessageID), web}
	case r.Source.Type == "scheduled" && task != nil:
		taskID := task.task.ID
		return &ScheduledSink{Web: web, Feishu: w.Feishu, Name: task.task.Name, Target: task.task.Target, OwnerOpenID: task.ownerOpenID,
			OwnerName: task.ownerName, OnDone: func(ok bool) {
				if err := w.Tasks.RecordResult(context.Background(), taskID, ok); err != nil {
					slog.Warn("record task result", "err", err)
				}
			}}
	}
	return web
}

func (w *Worker) taskInfo(ctx context.Context, taskID string) *taskInfo {
	// Also a task deleted meanwhile: the run still reports to its conversation.
	t, err := w.Tasks.ByID(ctx, taskID)
	if err != nil {
		return nil
	}
	info := &taskInfo{task: t}
	info.ownerName, _ = w.q.UserName(ctx, t.UserID)
	if ident, err := w.q.IdentityOfUser(ctx, query.IdentityOfUserParams{UserID: t.UserID, AppID: t.Target.AppID}); err == nil {
		info.ownerOpenID = ident.ExternalID
	}
	if t.Target.Type == "feishu_chat" {
		info.target = "飞书群「" + t.Target.Label + "」"
	} else {
		info.target = t.Target.Label + "的飞书私聊"
	}
	return info
}

func (w *Worker) webEvent(ctx context.Context, r *run, typ string, data any) {
	s := NewWebSink(w.Pool, r.TenantID, r.ConversationID, r.ID)
	s.mu.Lock()
	ack := s.emit(typ, data, true)
	s.closed = true
	close(s.jobs)
	s.mu.Unlock()
	wait(ctx, ack)
}

// activity tells the admin atlas what is happening; best effort.
func (w *Worker) activity(ctx context.Context, r *run, data map[string]any) {
	data["runId"] = r.ID
	data["userId"] = r.UserID
	data["at"] = time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	raw, _ := json.Marshal(data)
	if err := w.Notify.Publish(ctx, w.Pool, notify.Activity, r.TenantID+"|"+string(raw)); err != nil {
		slog.Debug("activity", "err", err)
	}
}

// EntryOf is a run's entry point: where it came from (web, scheduled), or the kind of Feishu chat.
func EntryOf(sourceType, conversationKind string) string {
	switch sourceType {
	case "scheduled", "web":
		return sourceType
	}
	if conversationKind == "feishu_group" {
		return "feishu_group"
	}
	return "feishu_p2p"
}

// agentSkills reads agents.skills: the skills the agent may use, or nil for every enabled skill.
func agentSkills(raw json.RawMessage) []string {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	list := []string{}
	_ = json.Unmarshal(raw, &list)
	return list
}

// modelHistory is the history as this run's model takes it: a model that cannot see gets no picture data.
func modelHistory(history []agent.Message, vision bool) []agent.Message {
	if vision {
		return history
	}
	return agent.WithoutImages(history)
}
