package runs

import (
	"context"
	"encoding/json"
	"errors"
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
	"orvia/internal/events"
	"orvia/internal/feishu"
	"orvia/internal/models"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
	"orvia/internal/platform/notify"
	"orvia/internal/platform/queue"
	"orvia/internal/sandbox"
	"orvia/internal/tasks"
	"orvia/internal/tools"
)

// 无人值守运行（定时任务）无法响应交互确认，也不允许自我管理定时任务，结果投递由系统统一完成。
var unattendedExcluded = map[string]bool{"send_message": true, "create_scheduled_task": true, "manage_scheduled_task": true}

// Worker 负责执行排队中的运行任务。同一对话通过数据库 advisory lock 保证串行执行，等待轮次的作业会主动 snooze 让出 worker；不同对话之间完全并发。
type Worker struct {
	river.WorkerDefaults[queue.RunArgs]

	Pool       *db.Pool
	Models     *models.Service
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

// 对话正忙时，排队任务让出 worker 后重新检查的等待间隔。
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
	defer func() {
		if err := lock.UnlockConversation(context.WithoutCancel(ctx), pending.ConversationID); err != nil {
			// 会话级锁跟着连接走：解锁失败时关掉这条连接，否则它回到连接池后锁一直不释放。
			slog.Warn("unlock conversation", "conversation", pending.ConversationID, "err", err)
			_ = conn.Conn().Close(context.WithoutCancel(ctx))
		}
	}()

	// 实际执行的未必是当前 job 对应的 run：同一对话按创建时间从早到晚依次处理，当前 job 对应的消息可能已被更早的 run 合并处理；每条消息都有独立 job，因此不会漏掉任何排队消息。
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
		if w.execute(ctx, r) {
			return nil
		}
	}
	return nil
}

// userError 的 msg 可以直接给员工看。
type userError struct{ msg string }

func (e *userError) Error() string { return e.msg }

// 将同一对话中同一用户后续排队的消息合并进当前正在执行的 lead run 中一并回答，避免逐条机械回复。
// 网页端通过 run_merged 事件将消息归并到吸纳位置，飞书端则回以表情确认；定时任务不吸纳任何排队消息。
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
		m := &run{RunRow: query.RunRow{
			ID: row.ID, TenantID: lead.TenantID, ConversationID: lead.ConversationID, AgentID: lead.AgentID,
			UserID: lead.UserID, Status: "merged", Prompt: row.Prompt, Source: row.Source,
		}}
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

const receivedEmoji = "OK"

type taskInfo struct {
	task        *tasks.Task
	ownerName   string
	ownerOpenID string
	target      string
}

// execute 返回 false 表示这个 run 在启动前已不再排队（例如被停止），调用方接着取下一个。
func (w *Worker) execute(jobCtx context.Context, r *run) bool {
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
		return true
	}
	kind, externalID := conv.Kind, conv.ExternalID
	ag, err := w.q.AgentByID(ctx, r.AgentID)
	if err != nil {
		failed(err)
		return true
	}
	systemPrompt := ag.SystemPrompt
	var toolNames []string
	_ = json.Unmarshal(ag.Tools, &toolNames)
	if n, err := w.q.StartRun(ctx, r.ID); err != nil {
		failed(err)
		return true
	} else if n == 0 {
		return false
	}

	var task *taskInfo
	if r.Source.Type == "scheduled" {
		task = w.taskInfo(ctx, r.Source.TaskID)
	}
	sink := w.sinkFor(r, task)
	if task != nil {
		w.webEvent(bg, r, "user", map[string]any{"text": r.Prompt, "name": task.ownerName, "userId": r.UserID, "via": "scheduled"})
	}
	sink.Start(ctx)

	finishFailed := func(err error) {
		failed(err)
		msg := "服务出了点问题，请稍后再试。"
		if u, ok := models.IsUnavailable(err); ok {
			msg = u.Msg
		} else if ue, ok := errors.AsType[*userError](err); ok {
			msg = ue.msg
		}
		sink.Finish(bg, End{Error: msg})
	}
	defer func() {
		if p := recover(); p != nil {
			finishFailed(fmt.Errorf("panic: %v", p))
		}
	}()

	// 入队时已经拦过一次；这里兜住排队期间被停用的成员，以及定时任务、立即运行等其他入口。
	if r.UserID != nil {
		active, err := w.q.UserActive(ctx, *r.UserID)
		if err == nil && !active {
			err = &userError{msg: disabledText}
		}
		if err != nil {
			finishFailed(err)
			return true
		}
	}

	cfg, err := w.Models.Resolve(ctx, r.TenantID, ag.ModelID)
	if err != nil {
		finishFailed(err)
		return true
	}
	llm, err := agent.NewModel(cfg)
	if err != nil {
		finishFailed(err)
		return true
	}

	history, seq, err := w.history(ctx, r.ConversationID)
	if err != nil {
		finishFailed(err)
		return true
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
	tc := &tools.Context{
		TenantID: r.TenantID, RunID: r.ID, AgentID: r.AgentID, ConversationID: r.ConversationID, Kind: kind,
		UserName: userName, Feishu: identity, Confirm: sink,
	}
	if r.UserID != nil {
		tc.UserID = *r.UserID
	}
	if kind != "web" && externalID != nil {
		tc.FeishuChatID = *externalID
	}
	deps := &tools.Deps{Pool: w.Pool, Feishu: w.Feishu, Auth: w.Auth, Actions: w.Actions, Tasks: w.Tasks}
	toolset := tools.Build(toolNames, tc, deps)
	conn := w.Connectors.ForRun(ctx, tc, toolNames, task != nil, deps)
	defer conn.Close()
	toolset = append(toolset, conn.Tools...)
	info := sandbox.RunInfo{
		TenantID: r.TenantID, ConversationID: r.ConversationID, RunID: r.ID, UserID: tc.UserID, Vision: cfg.Vision,
		OnOutputs: func(list []sandbox.LiveOutput) { w.webEvent(bg, r, "outputs", map[string]any{"files": list}) },
	}
	// save_to_feishu 由 sandbox 包实现，但开关属于飞书工具包。是否挂上不看提问的人有没有关联飞书，群聊里换人发言工具列表才不变；
	// 没关联的人用到时，AsUser 返回请他去关联的说明。
	if conn.Granted["save_to_feishu"] {
		info.SaveToDrive = func(ctx context.Context, name string, data []byte) (string, error) {
			return tools.AsUser(ctx, tc, deps, func(token string) (string, error) {
				return w.Feishu.SaveToDrive(ctx, tc.Feishu.AppID, token, name, data)
			})
		}
	}
	box := w.Sandbox.ForRun(ctx, info, slices.Contains(toolNames, tools.Computer), agentSkills(ag.Skills), sandbox.ParseComputer(ag.Computer))
	toolset = append(toolset, box.Tools...)
	labels := w.Connectors.Labels(ctx, r.TenantID)
	descs := w.Connectors.Descs(ctx, r.TenantID)
	describe := func(name string) ToolInfo {
		info := ToolInfo{Label: tools.Label(name), Desc: descs[name]}
		if l, ok := labels[name]; ok {
			info.Label = l
		} else if l, ok := sandbox.Labels[name]; ok {
			info.Label = l
		}
		return info
	}

	var taskCtx *TaskContext
	if task != nil {
		taskCtx = &TaskContext{Name: task.task.Name, Target: task.target}
	}
	say := func(m *run) string {
		text := m.Prompt
		if kind == "feishu_group" {
			text = userName + "：" + text
		}
		return Stamp(time.Now()) + text + w.attachments(ctx, m, box)
	}
	// 排队时合并进来的消息接在后面，一起作为这次的提问。
	parts := []string{say(r)}
	for _, m := range w.merge(ctx, r) {
		parts = append(parts, say(m))
	}
	prompt := strings.Join(parts, "\n\n")

	res := agent.Run(ctx, agent.RunOptions{
		MaxTurns: int(ag.MaxTurns),
		Model:    llm,
		System:   systemPrompt + conn.Prompt + box.Prompt + RunContext(kind, userName, taskCtx),
		Tools:    toolset,
		History:  modelHistory(history, cfg.Vision),
		Seq:      seq,
		Room:     cfg.Room(),
		Prompt:   prompt,
		Inbox: func() []string {
			var more []string
			for _, m := range w.merge(ctx, r) {
				more = append(more, say(m))
			}
			return more
		},
		OnEvent: func(e agent.Event) {
			sink.Event(e, describe)
			if e.Type == "tool_end" {
				w.activity(bg, r, map[string]any{"type": "tool", "tool": e.Name, "ok": !e.IsError, "ms": e.DurationMs})
				args, _ := json.Marshal(e.Args)
				output := []rune(e.Output)
				out := string(output[:min(len(output), 20_000)])
				ms := int32(e.DurationMs)
				if err := w.q.InsertAudit(bg, query.InsertAuditParams{
					TenantID: r.TenantID, RunID: &r.ID, UserID: r.UserID, AgentID: &r.AgentID,
					Tool: e.Name, Args: args, Output: &out, IsError: e.IsError, DurationMs: &ms,
				}); err != nil {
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
			if err := w.q.InsertMessage(bg, query.InsertMessageParams{
				TenantID: r.TenantID, ConversationID: r.ConversationID, RunID: &r.ID,
				Seq: int32(m.Seq), Role: m.Role, UserID: userID, Data: data,
			}); err != nil {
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
	// 回收沙箱产物设置超时上限，防止沙箱卡死导致整条对话一直持有锁。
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
	return true
}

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
	// 只加载续接运行所需的最小历史：最新一条压缩记录、它保留的消息及之后的新消息。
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

// worker 在运行中途异常退出，队列重新派发了同一个 running 状态的作业；已产生的消息已落库，此时应告知用户中断而不能重跑一遍。
func (w *Worker) interrupted(ctx context.Context, r *run) {
	msg := "interrupted"
	_ = w.q.FailRun(ctx, query.FailRunParams{ID: r.ID, Error: &msg})
	w.sinkFor(r, nil).Finish(ctx, End{Error: "处理到一半服务重启了，请再发一次。"})
}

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

func (w *Worker) sinkFor(r *run, task *taskInfo) Sink {
	web := NewWebSink(w.Pool, r.TenantID, r.ConversationID, r.ID)
	switch {
	case r.Source.Type == "feishu":
		return TeeSink{NewFeishuSink(w.Feishu, r.Source.AppID, r.Source.MessageID), web}
	case r.Source.Type == "scheduled" && task != nil:
		taskID := task.task.ID
		return &ScheduledSink{
			Web: web, Feishu: w.Feishu, Name: task.task.Name, Target: task.task.Target, OwnerOpenID: task.ownerOpenID,
			OwnerName: task.ownerName, OnDone: func(ok bool) {
				if err := w.Tasks.RecordResult(context.Background(), taskID, ok); err != nil {
					slog.Warn("record task result", "err", err)
				}
			},
		}
	}
	return web
}

func (w *Worker) taskInfo(ctx context.Context, taskID string) *taskInfo {
	// 若定时任务在执行前已被删除，仍可回退为普通运行并将结果记录到其对话中。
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
	if _, err := events.Emit(context.WithoutCancel(ctx), w.Pool, r.TenantID, r.ConversationID, &r.ID, typ, data); err != nil {
		slog.Warn("web event", "type", typ, "err", err)
	}
}

func (w *Worker) activity(ctx context.Context, r *run, data map[string]any) {
	data["runId"] = r.ID
	data["userId"] = r.UserID
	data["at"] = time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	raw, _ := json.Marshal(data)
	if err := w.Notify.Publish(ctx, w.Pool, notify.Activity, r.TenantID+"|"+string(raw)); err != nil {
		slog.Debug("activity", "err", err)
	}
}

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

// 解析 agents.skills：返回该智能体允许使用的技能列表，为 null 或空时返回 nil 表示开放全部已启用技能。
func agentSkills(raw json.RawMessage) []string {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	list := []string{}
	_ = json.Unmarshal(raw, &list)
	return list
}

func modelHistory(history []agent.Message, vision bool) []agent.Message {
	if vision {
		return history
	}
	return agent.WithoutImages(history)
}
