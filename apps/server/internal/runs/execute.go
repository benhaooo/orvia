package runs

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"time"

	"orvia/internal/agent"
	"orvia/internal/chat"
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

const receivedEmoji = "OK"

// acknowledge 给飞书里的消息加「OK」表情，表示已经一起处理了。
func (w *Worker) acknowledge(ctx context.Context, list []query.UserMessage) {
	for _, m := range list {
		if m.FeishuMessageID == nil {
			continue
		}
		rctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		if err := w.Feishu.React(rctx, *m.FeishuMessageID, receivedEmoji); err != nil {
			slog.Debug("react", "message", m.ID, "err", err)
		}
		cancel()
	}
}

type taskInfo struct {
	task        *tasks.Task
	ownerName   string
	ownerOpenID string
	target      string
}

func (w *Worker) runAgent(ctx context.Context, r *run, sink Sink, web *WebSink) (agent.RunResult, []files.File, error) {
	bg := context.WithoutCancel(ctx)
	kind, task := chat.Kind(r.conv.Kind), r.task
	// 收到消息时已经拦过一次；这里拦住等待期间被停用的成员。
	userName, err := w.q.ActiveMemberName(ctx, r.UserID)
	if db.NoRows(err) {
		err = &userError{msg: disabledText}
	}
	if err != nil {
		return agent.RunResult{}, nil, err
	}
	ag, err := w.q.AgentByID(ctx, r.AgentID)
	if err != nil {
		return agent.RunResult{}, nil, err
	}
	var toolNames []string
	_ = json.Unmarshal(ag.Tools, &toolNames)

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
	w.activity(bg, r, map[string]any{"type": "run", "userName": userName, "entry": kind})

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
		UserID: r.UserID, UserName: userName, FeishuOpenID: w.openID(ctx, r.UserID), Confirm: sink,
	}
	if r.conv.ExternalID != nil {
		tc.FeishuChatID = *r.conv.ExternalID
	}
	deps := &tools.Deps{Pool: w.Pool, Feishu: w.Feishu, Auth: w.Auth, Actions: w.Actions, Tasks: w.Tasks}
	toolset := tools.Build(toolNames, tc, deps)
	conn := w.Connectors.ForRun(ctx, tc, toolNames, task != nil, deps)
	defer conn.Close()
	toolset = append(toolset, conn.Tools...)
	info := sandbox.RunInfo{
		ConversationID: r.ConversationID, RunID: r.ID, UserID: r.UserID, Vision: cfg.Vision,
		OnOutputs: web.Outputs,
	}
	// save_to_feishu 由 sandbox 包实现，但开关属于飞书工具包。是否挂上不看提问的人有没有关联飞书，群聊里换人发言工具列表才不变；
	// 没关联的人用到时，AsUser 返回请他去关联的说明。
	if conn.Granted["save_to_feishu"] {
		info.SaveToDrive = func(ctx context.Context, name string, data []byte) (string, error) {
			return tools.AsUser(ctx, tc, deps, func(token string) (string, error) {
				return w.Feishu.SaveToDrive(ctx, token, name, data)
			})
		}
	}
	box := w.Sandbox.ForRun(ctx, info, slices.Contains(toolNames, tools.Computer), ag.Skills, sandbox.ParseComputer(ag.Computer))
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
	say := func(m query.UserMessage) string {
		speaker := ""
		if kind == chat.KindFeishuGroup {
			speaker = userName + "："
		}
		return Stamp(clock.Now()) + speaker + w.say(ctx, m, box)
	}
	// 第一条由回复卡片回应，一起处理的其他消息各加一个表情。
	w.acknowledge(ctx, r.messages[1:])
	parts := make([]string, len(r.messages))
	for i, m := range r.messages {
		parts[i] = say(m)
	}
	prompt := strings.Join(parts, "\n\n")

	webSearch := slices.Contains(toolNames, tools.WebSearch)
	system := ag.SystemPrompt + conn.Prompt + box.Prompt
	if webSearch {
		system += tools.WebSearchPrompt
	}
	// 只有网页能画出来；定时任务的结果发到飞书，也不用。
	if kind == chat.KindWeb && slices.Contains(toolNames, tools.Visuals) {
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
		ImagePrunedBefore: int(r.conv.ImagePrunedBeforeSeq),
		Room:              cfg.Room(),
		Prompt:            prompt,
		Inbox: func() []string {
			// 接收的消息在它自己的事务里推送，不经过写入队列，所以先等前面的推送写完。
			if err := web.Flush(ctx); err != nil {
				slog.Warn("flush pushes", "run", r.ID, "err", err)
			}
			list := w.acceptMore(ctx, r)
			w.acknowledge(ctx, list)
			more := make([]string, len(list))
			for i, m := range list {
				more[i] = say(m)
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
				web.Recorded(m)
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

// openID 返回成员在当前飞书应用下的 open_id；企业没有接入飞书或他没有关联时为空。
func (w *Worker) openID(ctx context.Context, userID string) string {
	if _, err := w.Feishu.Current(); err != nil {
		return ""
	}
	id, _ := w.q.FeishuOpenID(ctx, userID)
	return id
}

// platformSink 返回除网页以外的输出端：飞书的回复卡片，或定时任务的交付。都没有时为 nil。
func (w *Worker) platformSink(r *run) Sink {
	if id := r.messages[0].FeishuMessageID; id != nil {
		return NewFeishuSink(w.Feishu, w.Jobs, r.ID, *id)
	}
	if t := r.task; t != nil {
		return &ScheduledSink{
			Jobs: w.Jobs, RunID: r.ID, TaskID: t.task.ID, Name: t.task.Name, Target: t.task.Target,
			OwnerOpenID: t.ownerOpenID, OwnerName: t.ownerName,
		}
	}
	return nil
}

// taskInfo 返回会话所属的定时任务，其他会话返回 nil。
func (w *Worker) taskInfo(ctx context.Context, conv query.Conversation) (*taskInfo, error) {
	if chat.Kind(conv.Kind) != chat.KindScheduled {
		return nil, nil
	}
	t, err := w.Tasks.OfConversation(ctx, conv.ID)
	if err != nil {
		return nil, err
	}
	info := &taskInfo{task: t}
	info.ownerName, _ = w.q.UserName(ctx, t.UserID)
	info.ownerOpenID, _ = w.q.FeishuOpenID(ctx, t.UserID)
	if t.Target.Type == "feishu_chat" {
		info.target = "飞书群「" + t.Target.Label + "」"
	} else {
		info.target = t.Target.Label + "的飞书私聊"
	}
	return info, nil
}

func modelHistory(history []agent.Message, vision bool) []agent.Message {
	if vision {
		return history
	}
	return agent.WithoutImages(history)
}
