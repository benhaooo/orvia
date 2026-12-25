package runs

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"orvia/internal/agent"
	"orvia/internal/events"
	"orvia/internal/feishu"
	"orvia/internal/files"
	"orvia/internal/platform/clock"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
	"orvia/internal/platform/tooldesc"
	"orvia/internal/sandbox"
	"orvia/internal/tasks"
	"orvia/internal/tools"
)

// 定时任务无人值守，无法等待确认；结果由交付任务统一发送。
var unattendedExcluded = map[string]bool{"send_message": true, "create_scheduled_task": true, "manage_scheduled_task": true}

func (w *Worker) merge(ctx context.Context, lead *run, afterSeq int) []*run {
	// 停止期间不再合并：run 可能马上被打断，留在队列里的消息重启后照常处理。
	if w.stopping.Load() || lead.UserID == nil || lead.Source.Type == SourceScheduled {
		return nil
	}
	var rows []query.MergeQueuedRunsRow
	err := db.Tx(ctx, w.Pool, func(tx pgx.Tx) error {
		var err error
		rows, err = query.New(tx).MergeQueuedRuns(ctx, query.MergeQueuedRunsParams{LeadID: &lead.ID, AfterSeq: int32(afterSeq), ConversationID: lead.ConversationID, UserID: lead.UserID})
		if err != nil {
			return err
		}
		slices.SortFunc(rows, func(a, b query.MergeQueuedRunsRow) int {
			return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), strings.Compare(a.ID, b.ID))
		})
		for _, row := range rows {
			if _, err := events.Emit(ctx, tx, lead.ConversationID, &row.ID, events.RunMergedData{Into: lead.ID}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		slog.Warn("merge queued messages", "run", lead.ID, "err", err)
		return nil
	}
	out := make([]*run, 0, len(rows))
	for _, row := range rows {
		m := &run{RunRow: query.RunRow{
			ID: row.ID, ConversationID: lead.ConversationID, AgentID: lead.AgentID,
			UserID: lead.UserID, Status: string(StatusMerged), Prompt: row.Prompt, Source: row.Source,
		}}
		_ = json.Unmarshal(row.Source, &m.Source)
		if m.Source.Type == SourceFeishu && m.Source.MessageID != "" {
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

func (w *Worker) runAgent(ctx context.Context, r *run, conv query.Conversation, ag query.Agent, task *taskInfo, sink Sink, web *WebSink) (agent.RunResult, []files.File, error) {
	bg := context.WithoutCancel(ctx)
	kind, externalID := conv.Kind, conv.ExternalID
	var toolNames []string
	_ = json.Unmarshal(ag.Tools, &toolNames)
	// 入队时已经拦过一次；这里兜住排队期间被停用的成员，以及定时任务、立即运行等其他入口。
	if r.UserID != nil {
		active, err := w.q.UserActive(ctx, *r.UserID)
		if err == nil && !active {
			err = &userError{msg: disabledText}
		}
		if err != nil {
			return agent.RunResult{}, nil, err
		}
	}

	cfg, err := w.Models.Resolve(ctx, ag.ModelID)
	if err != nil {
		return agent.RunResult{}, nil, err
	}
	llm, err := agent.NewModel(cfg)
	if err != nil {
		return agent.RunResult{}, nil, err
	}

	history, seq, err := w.history(ctx, r.ConversationID)
	if err != nil {
		return agent.RunResult{}, nil, err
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
		RunID: r.ID, AgentID: r.AgentID, ConversationID: r.ConversationID, Kind: kind,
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
		ConversationID: r.ConversationID, RunID: r.ID, UserID: tc.UserID, Vision: cfg.Vision,
		OnOutputs: func(list []sandbox.LiveOutput) { web.outputs(events.OutputsData{Files: list}) },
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
	labels := w.Connectors.Labels(ctx)
	descs := w.Connectors.Descs(ctx)
	describe := func(name string) ToolInfo {
		info := ToolInfo{Label: tools.Label(name), Desc: descs[name]}
		if name == tools.WebSearch {
			info.Desc = tooldesc.Desc{Kind: tooldesc.KindRead, Summary: "query"}
		}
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
		return Stamp(clock.Now()) + text + uiNote(m.Source.UI) + w.attachments(ctx, m, box)
	}
	// 排队时合并进来的消息接在后面，一起作为这次的提问。
	parts := []string{say(r)}
	for _, m := range w.merge(ctx, r, 0) {
		parts = append(parts, say(m))
	}
	prompt := strings.Join(parts, "\n\n")

	webSearch := slices.Contains(toolNames, tools.WebSearch)
	system := ag.SystemPrompt + conn.Prompt + box.Prompt
	if webSearch {
		system += tools.WebSearchPrompt
	}
	// 只有网页能画出来；定时任务的结果发到飞书，也不用。
	if kind == "web" && task == nil && slices.Contains(toolNames, tools.Visuals) {
		system += tools.VisualsPrompt
	}
	res := agent.Run(ctx, agent.RunOptions{
		MaxTurns:  int(ag.MaxTurns),
		Model:     llm,
		System:    system + RunContext(kind, userName, taskCtx),
		Tools:     toolset,
		WebSearch: webSearch,
		History:   modelHistory(history, cfg.Vision),
		Seq:       seq,
		// 同一会话同时只执行一个 run，开始时读到的水位线就是最新值。
		ImagePrunedBefore: int(conv.ImagePrunedBeforeSeq),
		Room:              cfg.Room(),
		Prompt:            prompt,
		Inbox: func() []string {
			var more []string
			for _, m := range w.merge(ctx, r, seq) {
				more = append(more, say(m))
			}
			return more
		},
		OnEvent: func(e agent.Event) {
			sink.Event(e, describe)
			if e.Type == "tool_end" {
				w.activity(bg, r, map[string]any{"type": "tool", "tool": e.Name, "ok": !e.IsError, "ms": e.DurationMs})
			}
		},
		OnMessage: func(m agent.Message) error {
			err := w.recordMessage(bg, r, m, describe)
			if err == nil {
				seq = m.Seq
			}
			return err
		},
		OnImagePrune: func(beforeSeq int) error { return w.pruneImages(bg, r, beforeSeq) },
	})
	// run 只会因为三件事中断：员工点停止、超时、服务停止。前两种照常收尾，服务停止时没有时间回收成品。
	if errors.Is(ctx.Err(), context.Canceled) && !errors.Is(context.Cause(ctx), errStopped) {
		return agent.RunResult{}, nil, errInterrupted
	}
	fctx, cancel := context.WithTimeout(bg, 2*time.Minute)
	defer cancel()
	return res, box.Finish(fctx), nil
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
		name, data, err := w.Feishu.Download(ctx, r.Source.AppID, r.Source.MessageID, feishu.Attachment(a))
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

func (w *Worker) requester(ctx context.Context, r *run) (string, *tools.Identity) {
	if r.UserID == nil {
		return "未知成员", nil
	}
	name, err := w.q.UserName(ctx, *r.UserID)
	if err != nil {
		name = "未知成员"
	}
	appID := r.Source.AppID
	if r.Source.Type != SourceFeishu {
		app, err := w.Feishu.Current()
		if err != nil {
			return name, nil
		}
		appID = app.AppID
	}
	openID, err := w.q.IdentityOfUser(ctx, query.IdentityOfUserParams{UserID: *r.UserID, AppID: appID})
	if err != nil {
		return name, nil
	}
	return name, &tools.Identity{AppID: appID, OpenID: openID}
}

func (w *Worker) sinkFor(r *run, task *taskInfo, web *WebSink) Sink {
	if p := w.platformSink(r, task); p != nil {
		return TeeSink{p, web}
	}
	return web
}

// platformSink 返回来源平台的输出端，网页来源（或定时任务已被删除）时为 nil。
func (w *Worker) platformSink(r *run, task *taskInfo) Sink {
	switch {
	case r.Source.Type == SourceFeishu:
		return NewFeishuSink(w.Feishu, w.Jobs, r.ID, r.Source.AppID, r.Source.MessageID)
	case r.Source.Type == SourceScheduled && task != nil:
		return &ScheduledSink{
			Jobs: w.Jobs, RunID: r.ID, TaskID: task.task.ID, Name: task.task.Name, Target: task.task.Target,
			OwnerOpenID: task.ownerOpenID, OwnerName: task.ownerName,
		}
	}
	return nil
}

func (w *Worker) taskInfo(ctx context.Context, taskID string) *taskInfo {
	// 若定时任务在执行前已被删除，仍可回退为普通运行并将结果记录到其对话中。
	t, err := w.Tasks.ByID(ctx, taskID)
	if err != nil {
		return nil
	}
	info := &taskInfo{task: t}
	info.ownerName, _ = w.q.UserName(ctx, t.UserID)
	if openID, err := w.q.IdentityOfUser(ctx, query.IdentityOfUserParams{UserID: t.UserID, AppID: t.Target.AppID}); err == nil {
		info.ownerOpenID = openID
	}
	if t.Target.Type == "feishu_chat" {
		info.target = "飞书群「" + t.Target.Label + "」"
	} else {
		info.target = t.Target.Label + "的飞书私聊"
	}
	return info
}

func EntryOf(sourceType SourceType, conversationKind string) string {
	if sourceType == SourceScheduled || sourceType == SourceWeb {
		return string(sourceType)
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
