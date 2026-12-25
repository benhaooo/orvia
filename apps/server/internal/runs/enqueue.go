package runs

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"regexp"

	"github.com/jackc/pgx/v5"

	"orvia/internal/access"
	"orvia/internal/auth"
	"orvia/internal/chat"
	"orvia/internal/feishu"
	"orvia/internal/platform/apperr"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
	"orvia/internal/platform/notify"
	"orvia/internal/platform/queue"
	"orvia/internal/timeline"
)

type Enqueuer struct {
	pool      *db.Pool
	q         *query.Queries
	queue     queue.Enqueuer
	notify    notify.Notifier
	feishu    *feishu.Service
	access    *access.Access
	publicURL string
}

func NewEnqueuer(pool *db.Pool, q queue.Enqueuer, n notify.Notifier, f *feishu.Service, a *access.Access, publicURL string) *Enqueuer {
	return &Enqueuer{pool: pool, q: query.New(pool), queue: q, notify: n, feishu: f, access: a, publicURL: publicURL}
}

// replyUUID 把飞书消息 ID 转成不超过 50 字符的去重键（飞书 uuid 上限 50 字符）。
func replyUUID(messageID string) string {
	if len(messageID) <= 50 {
		return messageID
	}
	sum := sha256.Sum256([]byte(messageID))
	return hex.EncodeToString(sum[:25])
}

func (e *Enqueuer) EnqueueFeishu(ctx context.Context, m feishu.Inbound) error {
	app, err := e.q.FeishuApp(ctx)
	if err != nil && !db.NoRows(err) {
		return err
	}
	if !app.Enabled || app.AppID != m.AppID {
		slog.Warn("message from a Feishu app that is replaced or off", "app", m.AppID)
		return nil
	}
	userID, err := feishu.MemberFor(ctx, e.pool, feishu.Account{AppID: m.AppID, OpenID: m.OpenID, UnionID: m.UnionID},
		func() string { return e.feishu.UserName(ctx, m.OpenID) })
	if errors.Is(err, feishu.ErrDisabled) {
		// 不存消息，只回复一句说明。
		_, err := e.feishu.ReplyCard(ctx, m.MessageID, feishu.ReplyCard(feishu.ReplyCardState{Text: disabledText}), replyUUID(m.MessageID))
		return err
	}
	if _, ok := errors.AsType[*feishu.JoinDeniedError](err); ok {
		// 不建成员，也不存消息。用消息 ID 去重，飞书重复投递时不会刷屏。
		_, err := e.feishu.ReplyCard(ctx, m.MessageID, feishu.LinkAccountCard(e.publicURL+"/me"), replyUUID(m.MessageID))
		return err
	}
	if err != nil {
		return err
	}
	kind := chat.KindFeishuP2P
	var owner *string
	if m.ChatType == "group" {
		kind = chat.KindFeishuGroup
	} else {
		// 单聊会话归属该用户本人（也可在网页端查看），群聊则归属所有群成员共有。
		owner = &userID
	}
	conv, err := e.q.UpsertFeishuConversation(ctx, query.UpsertFeishuConversationParams{
		AgentID: app.AgentID, Kind: string(kind), ExternalID: &m.ChatID, UserID: owner,
	})
	if err != nil {
		return err
	}
	if kind == chat.KindFeishuGroup && conv.Title == nil {
		if name := e.feishu.ChatName(ctx, m.ChatID); name != "" {
			_ = e.q.SetConversationTitle(ctx, query.SetConversationTitleParams{ID: conv.ID, Title: &name})
		}
	}

	attachments := make([]attachment, len(m.Attachments))
	for i, a := range m.Attachments {
		attachments[i] = attachment{Name: a.Name, Feishu: &a.Resource}
	}
	msg := query.AddUserMessageParams{
		ConversationID: conv.ID, UserID: userID, Text: m.Text, Via: string(chat.ViaFeishu), FeishuMessageID: &m.MessageID,
		Attachments: listJSON(attachments), Status: string(chat.MessagePending),
	}
	// 看不懂的消息也存下来，飞书重复投递时才不会再回复一次。
	refusal := ""
	switch {
	case m.Unsupported:
		refusal = "暂时只能看懂文字、图片和文件消息。"
	case m.Text == "" && len(attachments) == 0:
		refusal = "请直接在消息里写上你的问题。"
	}
	if refusal != "" {
		msg.Status = string(chat.MessageUnsupported)
	}
	added := false
	err = db.Tx(ctx, e.pool, func(tx pgx.Tx) error {
		q := query.New(tx)
		var err error
		if msg.UserName, err = q.ActiveMemberName(ctx, userID); err != nil {
			return err
		}
		row, err := q.AddUserMessage(ctx, msg)
		if db.NoRows(err) {
			return nil // 飞书重复投递的同一条消息
		}
		if err != nil {
			return err
		}
		added = true
		if refusal != "" {
			return nil
		}
		return e.wait(ctx, tx, row)
	})
	if err != nil || !added || refusal == "" {
		return err
	}
	_, err = e.feishu.ReplyCard(ctx, m.MessageID, feishu.ReplyCard(feishu.ReplyCardState{Text: refusal}), "")
	return err
}

var whitespace = regexp.MustCompile(`\s+`)

const disabledText = "你的账号已停用，暂时不能使用。有问题请联系管理员。"

var ErrScheduled = errors.New("这是定时任务的运行记录，不能在这里发消息")

type WebMessage struct {
	Text  string
	Files []string
	UI    []chat.UIState
}

// 处理网页端发送的消息：网页会话直接在网页运行并回复；若目标为飞书会话，机器人会先代发一条消息到飞书群/单聊，再按飞书消息流程回复，保证两端聊天记录一致。
// 返回员工消息的 ID；若会话不属于当前用户，返回空。
func (e *Enqueuer) EnqueueWeb(ctx context.Context, u *auth.User, conversationID string, msg WebMessage) (string, error) {
	conv, err := e.access.Conversation(ctx, u, conversationID)
	if err != nil || conv == nil {
		return "", err
	}
	kind := chat.Kind(conv.Kind)
	if kind == chat.KindScheduled {
		return "", ErrScheduled
	}
	var files []chat.Attachment
	if len(msg.Files) > 0 {
		rows, err := e.q.InputFiles(ctx, query.InputFilesParams{ConversationID: conv.ID, Ids: msg.Files})
		if err != nil {
			return "", err
		}
		if len(rows) != len(msg.Files) {
			return "", apperr.Invalidf("有附件已经不存在，请重新上传")
		}
		for _, f := range rows {
			files = append(files, chat.Attachment{FileID: f.ID, Name: f.Name, Size: f.Size})
		}
	}
	var feishuMessageID *string
	if kind != chat.KindWeb {
		if _, err := e.feishu.Current(); err != nil || conv.ExternalID == nil {
			return "", errors.New("这个飞书入口已停用")
		}
		mirrored := "（来自网页）" + wording(msg.Text, files)
		if kind == chat.KindFeishuGroup {
			mirrored = u.Name + "（来自网页）：" + wording(msg.Text, files)
		}
		id, err := e.feishu.SendText(ctx, "chat_id", *conv.ExternalID, mirrored)
		if err != nil {
			return "", err
		}
		feishuMessageID = &id
	}

	var id string
	err = db.Tx(ctx, e.pool, func(tx pgx.Tx) error {
		q := query.New(tx)
		row, err := q.AddUserMessage(ctx, query.AddUserMessageParams{
			ConversationID: conv.ID, UserID: u.ID, UserName: u.Name, Text: msg.Text, Via: string(chat.ViaWeb), FeishuMessageID: feishuMessageID,
			Attachments: listJSON(files), Ui: listJSON(msg.UI), Status: string(chat.MessagePending),
		})
		if err != nil {
			return err
		}
		id = row.ID
		if err := q.TouchConversation(ctx, conv.ID); err != nil {
			return err
		}
		if conv.Title == nil && kind == chat.KindWeb {
			title := []rune(whitespace.ReplaceAllString(cmp.Or(msg.Text, chat.Names(files)), " "))
			t := string(title[:min(len(title), 40)])
			if err := q.SetConversationTitle(ctx, query.SetConversationTitleParams{ID: conv.ID, Title: &t}); err != nil {
				return err
			}
			if err := e.queue.EnqueueTitle(ctx, tx, conv.ID, t); err != nil {
				return err
			}
		}
		return e.wait(ctx, tx, row)
	})
	return id, err
}

// wait 让新消息出现在网页上并等待处理。
func (e *Enqueuer) wait(ctx context.Context, tx pgx.Tx, m query.UserMessage) error {
	if err := timeline.EmitUser(ctx, tx, m, false); err != nil {
		return err
	}
	return e.queue.EnqueueMessages(ctx, tx, m.ConversationID)
}

// Stop 取消 u 在这个会话里等待的消息，并停止正在处理他消息的 run。群聊里别人的消息和 run 不受影响。
// 若会话不属于当前用户，返回 false。
func (e *Enqueuer) Stop(ctx context.Context, u *auth.User, conversationID string) (bool, error) {
	conv, err := e.access.Conversation(ctx, u, conversationID)
	if err != nil || conv == nil {
		return false, err
	}
	return true, db.Tx(ctx, e.pool, func(tx pgx.Tx) error {
		q := query.New(tx)
		if _, err := q.LockConversation(ctx, conv.ID); err != nil {
			return err
		}
		cancelled, err := q.CancelMessages(ctx, query.CancelMessagesParams{ConversationID: conv.ID, UserID: u.ID})
		if err != nil {
			return err
		}
		for _, m := range cancelled {
			if err := timeline.EmitUser(ctx, tx, m, false); err != nil {
				return err
			}
		}
		running, err := q.RunningRun(ctx, conv.ID)
		if db.NoRows(err) || (err == nil && running.UserID != u.ID) {
			return nil
		}
		if err != nil {
			return err
		}
		return e.notify.Publish(ctx, tx, notify.Abort, running.ID)
	})
}
