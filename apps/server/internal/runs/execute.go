package runs

import (
	"context"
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
	"orvia/internal/sandbox"
	"orvia/internal/tools"
)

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
	toolNames, err := w.q.AgentTools(ctx, r.AgentID)
	if err != nil {
		return agent.RunResult{}, nil, err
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
	w.activity(bg, r, map[string]any{"type": "run", "userName": userName, "entry": kind})

	box := w.Sandbox.ForRun(ctx, sandbox.RunInfo{
		ConversationID: r.ConversationID, RunID: r.ID, UserID: r.UserID, Vision: cfg.Vision,
		OnOutputs: web.Outputs,
	}, ag.ComputerEnabled, ag.Skills, sandbox.ParseComputer(ag.Computer))
	tc := &tools.Context{
		AgentID: r.AgentID, Kind: kind, UserID: r.UserID, UserName: userName, FeishuOpenID: w.openID(ctx, r.UserID),
	}
	if r.conv.ExternalID != nil {
		tc.FeishuChatID = *r.conv.ExternalID
	}
	if box.Active() {
		tc.Outputs = box
	}
	deps := &tools.Deps{Pool: w.Pool, Feishu: w.Feishu, Auth: w.Auth, Tasks: w.Tasks}
	feishuTools, feishuGuide, err := tools.BuildFeishu(ctx, toolNames, tc, deps)
	if err != nil {
		return agent.RunResult{}, nil, err
	}
	conn := w.Connectors.ForRun(ctx, tc, toolNames)
	defer conn.Close()
	external := slices.Concat(feishuTools, conn.Tools)
	toolset := slices.Concat(tools.Build(toolNames, tc, deps), external, box.Tools)
	guides := append([]tools.Guide{feishuGuide}, conn.Guides...)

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

	system := ag.SystemPrompt + externalPrompt(external, guides) + box.Prompt
	if ag.WebSearch {
		system += webSearchPrompt
	}
	// 只有网页能画出来；定时任务的结果可能发到飞书，也不用。
	if kind == chat.KindWeb && ag.Visuals {
		system += visualsPrompt
	}
	res := agent.Run(ctx, agent.RunOptions{
		MaxTurns:  int(ag.MaxTurns),
		Model:     llm,
		System:    system + RunContext(kind, userName, task),
		Tools:     toolset,
		WebSearch: ag.WebSearch,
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
		Confirm: func(ctx context.Context, c agent.Confirmation) (func(int, bool, string), string, error) {
			return w.confirm(ctx, r, c, sink)
		},
		OnUnauthorized: func(missing []*agent.UnauthorizedError) (string, error) {
			return w.askAuthorization(bg, r, tc.FeishuOpenID, missing)
		},
		OnEvent: func(e agent.Event) {
			sink.Event(e)
			if e.Type == "tool_end" {
				w.activity(bg, r, map[string]any{"type": "tool", "tool": e.Name, "label": e.Meta.Label, "ok": !e.IsError, "ms": e.DurationMs})
			}
		},
		OnMessage: func(m agent.Message) error {
			err := w.recordMessage(bg, r, m)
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

// prepare 查出 run 回复的是飞书消息，还是属于一个定时任务。
func (w *Worker) prepare(ctx context.Context, r *run) (err error) {
	// 不随停止取消：这时停止要按「已停止」收尾，不能变成查询失败。
	ctx = context.WithoutCancel(ctx)
	if chat.Kind(r.conv.Kind) == chat.KindScheduled {
		r.task, err = w.Tasks.OfConversation(ctx, r.ConversationID)
		return err
	}
	first := r.messages[0]
	replyTo := first.FeishuMessageID
	if chat.Via(first.Via) == chat.ViaAuthorization && r.conv.ExternalID != nil {
		// 系统补的消息不在飞书里，机器人接着回复被打断的那次提问。
		id, err := w.q.InterruptedQuestion(ctx, query.InterruptedQuestionParams{ConversationID: r.ConversationID, UserID: r.UserID, RunID: &r.ID})
		if err != nil && !db.NoRows(err) {
			return err
		}
		replyTo = db.NilIfEmpty(id)
	}
	if replyTo != nil {
		r.card = NewFeishuSink(w.Feishu, r.ID, *replyTo)
	}
	return nil
}

func modelHistory(history []agent.Message, vision bool) []agent.Message {
	if vision {
		return history
	}
	return agent.WithoutImages(history)
}
