package runs

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/jackc/pgx/v5"

	"orvia/internal/agent"
	"orvia/internal/chat"
	"orvia/internal/feishu"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
	"orvia/internal/platform/queue"
	"orvia/internal/timeline"
)

// askAuthorization 在缺少员工本人的授权时，把授权链接交给他，返回这次回复的最后一段文字。openID 为空表示他没有关联飞书。
func (w *Worker) askAuthorization(ctx context.Context, r *run, openID string, missing []*agent.UnauthorizedError) (string, error) {
	targets, links := make([]string, len(missing)), make([]feishu.AuthLink, len(missing))
	hint := ""
	for i, m := range missing {
		targets[i] = m.Target
		if m.Target == feishu.AuthTarget {
			links[i] = w.Auth.AuthLink(r.UserID)
		} else {
			links[i] = w.Connectors.AuthLink(m.Target, m.System, r.UserID)
		}
		if hint == "" {
			hint = m.Hint
		}
	}
	// 先记下再给链接，否则他授权得快时，这边还不知道在等什么。没有记下就不能往下走：结束时会以为都授权了，立刻接着回答，又停在这里。
	n, err := w.q.BlockRun(ctx, query.BlockRunParams{ID: r.ID, Targets: targets})
	if err == nil && n != 1 {
		err = fmt.Errorf("affected %d rows", n)
	}
	if err != nil {
		return "", fmt.Errorf("record what run %s waits for: %w", r.ID, err)
	}
	sendCard := func() bool {
		err := w.Feishu.SendAuthCard(ctx, openID, links)
		if err != nil {
			slog.Warn("send the authorization card", "run", r.ID, "err", err)
		}
		return err == nil
	}

	need := "需要先授权" + systems(missing)
	withLinks := need + "：[去授权](" + links[0].URL + ")。"
	if len(links) > 1 {
		lines := make([]string, len(links))
		for i, l := range links {
			lines[i] = "- 「" + l.System + "」：[去授权](" + l.URL + ")"
		}
		withLinks = "需要先授权下面几个系统：\n\n" + strings.Join(lines, "\n") + "\n\n"
	}
	var text string
	switch chat.Kind(r.conv.Kind) {
	case chat.KindFeishuGroup:
		// 链接只能由提问的人用，不发到群里。
		if sendCard() {
			text = need + "，授权卡片已经私聊发给你了。授权后我会接着回答。"
		} else {
			text = need + "，但授权卡片没能私聊发给你。请到网页上新建一个对话再问一次，按提示完成授权。"
		}
	case chat.KindScheduled:
		if openID != "" {
			sendCard()
		}
		text = withLinks + "授权后可以在「定时任务」里再运行一次。"
	default:
		text = withLinks + "授权后我会接着回答。"
	}
	return text + hint, nil
}

// systems 列出要授权的系统，例如：「知识库」「飞书」。
func systems(missing []*agent.UnauthorizedError) string {
	var b strings.Builder
	for _, m := range missing {
		fmt.Fprintf(&b, "「%s」", m.System)
	}
	return b.String()
}

// Authorized 在成员授权了 target 之后，让因此停下的对话接着回答。返回有没有对话接着回答。
// 只针对 userID 自己的 run；还缺其他系统时等全部授权。
func (e *Enqueuer) Authorized(ctx context.Context, userID, target string) bool {
	// 令牌已经存好，员工这时关掉页面也要接着回答。
	ctx = context.WithoutCancel(ctx)
	blocked, err := e.q.BlockedRuns(ctx, query.BlockedRunsParams{UserID: userID, Target: target})
	if err != nil {
		slog.Error("find runs waiting for authorization", "user", userID, "target", target, "err", err)
		return false
	}
	resumed := false
	for _, r := range blocked {
		ok := false
		err := db.Tx(ctx, e.pool, func(tx pgx.Tx) error {
			q := query.New(tx)
			if _, err := q.LockConversation(ctx, r.ConversationID); err != nil {
				return err
			}
			// 没有改动时，说明同时进来的另一次授权已经处理了。
			if n, err := q.UnblockRun(ctx, query.UnblockRunParams{ID: r.ID, Target: target}); err != nil || n == 0 {
				return err
			}
			var err error
			ok, err = resume(ctx, tx, r.ID, e.queue.EnqueueMessages)
			return err
		})
		if err != nil {
			slog.Error("continue after authorization", "run", r.ID, "err", err)
			continue
		}
		resumed = resumed || ok
	}
	return resumed
}

const resumeText = "授权好了，请继续回答刚才的问题。"

// resume 在 runID 等的授权都有了、也已经结束时，替员工补一条消息，让智能体接着回答。要先锁住会话那一行。
func resume(ctx context.Context, tx pgx.Tx, runID string, enqueue func(context.Context, pgx.Tx, string) error) (bool, error) {
	q := query.New(tx)
	r, err := q.ReadyToResume(ctx, runID)
	if db.NoRows(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	name, err := q.ActiveMemberName(ctx, r.UserID)
	if db.NoRows(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	m, err := q.AddUserMessage(ctx, query.AddUserMessageParams{
		ConversationID: r.ConversationID, UserID: r.UserID, UserName: name, Text: resumeText,
		Via: string(chat.ViaAuthorization), Status: string(chat.MessagePending),
	})
	if err != nil {
		return false, err
	}
	if err := timeline.EmitUser(ctx, tx, m, false); err != nil {
		return false, err
	}
	return true, enqueue(ctx, tx, r.ConversationID)
}

func (w *Worker) enqueue(ctx context.Context, tx pgx.Tx, conversationID string) error {
	_, err := w.Jobs.InsertTx(ctx, tx, queue.MessagesArgs{ConversationID: conversationID}, nil)
	return err
}
