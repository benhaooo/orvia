package runs

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"

	"orvia/internal/access"
	"orvia/internal/auth"
	"orvia/internal/feishu"
	"orvia/internal/platform/apperr"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
	"orvia/internal/platform/notify"
	"orvia/internal/platform/queue"
	"orvia/internal/timeline"
)

type Enqueuer struct {
	pool   *db.Pool
	q      *query.Queries
	queue  queue.Enqueuer
	notify notify.Notifier
	feishu *feishu.Service
	access *access.Access
}

func NewEnqueuer(pool *db.Pool, q queue.Enqueuer, n notify.Notifier, f *feishu.Service, a *access.Access) *Enqueuer {
	return &Enqueuer{pool: pool, q: query.New(pool), queue: q, notify: n, feishu: f, access: a}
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
		// 不记 run，只回复一句说明。
		_, err := e.feishu.ReplyCard(ctx, m.MessageID, feishu.ReplyCard(feishu.ReplyCardState{Text: disabledText}), "")
		return err
	}
	if err != nil {
		return err
	}
	kind := "feishu_p2p"
	var owner *string
	if m.ChatType == "group" {
		kind = "feishu_group"
	} else {
		// 单聊会话归属该用户本人（也可在网页端查看），群聊则归属所有群成员共有。
		owner = &userID
	}
	conv, err := e.q.UpsertFeishuConversation(ctx, query.UpsertFeishuConversationParams{
		AgentID: app.AgentID, Kind: kind, ExternalID: &m.ChatID, UserID: owner,
	})
	if err != nil {
		return err
	}
	if kind == "feishu_group" && conv.Title == nil {
		if name := e.feishu.ChatName(ctx, m.ChatID); name != "" {
			_ = e.q.SetConversationTitle(ctx, query.SetConversationTitleParams{ID: conv.ID, Title: &name})
		}
	}

	attachments := make([]Attachment, len(m.Attachments))
	for i, a := range m.Attachments {
		attachments[i] = Attachment(a)
	}
	source := Source{Type: SourceFeishu, ChatID: m.ChatID, MessageID: m.MessageID, Attachments: attachments}
	unsupported := m.Unsupported || m.Text == ""
	var runID string
	err = db.Tx(ctx, e.pool, func(tx pgx.Tx) error {
		q := query.New(tx)
		name, err := q.ActiveMemberName(ctx, userID)
		if err != nil {
			return err
		}
		source.UserName = name
		rawSource, _ := json.Marshal(source)
		status, errMsg := StatusQueued, (*string)(nil)
		if unsupported {
			s := "unsupported message"
			status, errMsg = StatusFailed, &s
		}
		row, err := q.InsertFeishuRun(ctx, query.InsertFeishuRunParams{
			ConversationID: conv.ID, AgentID: conv.AgentID,
			UserID: &userID, Prompt: m.Text, Source: rawSource, ExternalMessageID: &m.MessageID, Status: string(status), Error: errMsg,
		})
		if db.NoRows(err) {
			return nil // 同一条飞书事件的重复投递，幂等忽略
		}
		if err != nil {
			return err
		}
		runID = row.ID
		if unsupported {
			return nil
		}
		return e.wait(ctx, tx, row)
	})
	if err != nil || runID == "" {
		return err
	}
	if unsupported {
		text := "请直接在消息里写上你的问题。"
		if m.Unsupported {
			text = "暂时只能看懂文字、图片和文件消息。"
		}
		_, err := e.feishu.ReplyCard(ctx, m.MessageID, feishu.ReplyCard(feishu.ReplyCardState{Text: text}), "")
		return err
	}
	return nil
}

var whitespace = regexp.MustCompile(`\s+`)

const disabledText = "你的账号已停用，暂时不能使用。有问题请联系管理员。"

var ErrScheduled = errors.New("这是定时任务的运行记录，不能在这里发消息")

type WebMessage struct {
	Text  string
	Files []string
	// 含义见 Source.UI；只用于网页会话，其他会话忽略。
	UI []UIState
}

// 处理网页端发送的消息：网页会话直接在网页运行并回复；若目标为飞书会话，机器人会先代发一条消息到飞书群/单聊，再按飞书消息流程回复，保证两端聊天记录一致。
// 若会话不属于当前用户，返回空 runID。
func (e *Enqueuer) EnqueueWeb(ctx context.Context, u *auth.User, conversationID string, msg WebMessage) (string, error) {
	text, fileIDs := msg.Text, msg.Files
	conv, err := e.access.Conversation(ctx, u, conversationID)
	if err != nil || conv == nil {
		return "", err
	}
	if conv.Kind == "scheduled" {
		return "", ErrScheduled
	}
	var files []query.InputFilesRow
	if len(fileIDs) > 0 {
		if files, err = e.q.InputFiles(ctx, query.InputFilesParams{ConversationID: conv.ID, Ids: fileIDs}); err != nil {
			return "", err
		}
		if len(files) != len(fileIDs) {
			return "", apperr.Invalidf("有附件已经不存在，请重新上传")
		}
	}
	shown := text
	if text == "" {
		names := make([]string, len(files))
		for i, f := range files {
			names[i] = f.Name
		}
		text = "（发来了文件：" + strings.Join(names, "、") + "）"
	}
	source := Source{Type: SourceWeb, UI: msg.UI}
	var externalID *string
	if conv.Kind != "web" {
		if _, err := e.feishu.Current(); err != nil || conv.ExternalID == nil {
			return "", errors.New("这个飞书入口已停用")
		}
		mirrored := "（来自网页）" + text
		if conv.Kind == "feishu_group" {
			mirrored = u.Name + "（来自网页）：" + text
		}
		messageID, err := e.feishu.SendText(ctx, "chat_id", *conv.ExternalID, mirrored)
		if err != nil {
			return "", err
		}
		source = Source{Type: SourceFeishu, ChatID: *conv.ExternalID, MessageID: messageID}
		externalID = &messageID
	}
	source.DisplayText, source.UserName, source.Via = &shown, u.Name, SourceWeb
	for _, f := range files {
		source.Files = append(source.Files, AttachmentSummary{ID: f.ID, Name: f.Name, Size: f.Size})
	}
	source.Uploads = fileIDs
	rawSource, _ := json.Marshal(source)

	var runID string
	err = db.Tx(ctx, e.pool, func(tx pgx.Tx) error {
		q := query.New(tx)
		row, err := q.InsertRun(ctx, query.InsertRunParams{
			ConversationID: conv.ID, AgentID: conv.AgentID,
			UserID: &u.ID, Prompt: text, Source: rawSource, ExternalMessageID: externalID,
		})
		if err != nil {
			return err
		}
		runID = row.ID
		if err := q.TouchConversation(ctx, conv.ID); err != nil {
			return err
		}
		if conv.Title == nil && conv.Kind == "web" {
			title := []rune(whitespace.ReplaceAllString(text, " "))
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
	return runID, err
}

// wait 让新消息出现在网页上并等待处理。
func (e *Enqueuer) wait(ctx context.Context, tx pgx.Tx, r query.Run) error {
	if err := timeline.EmitUser(ctx, tx, r, timeline.UserWaiting, nil); err != nil {
		return err
	}
	return e.queue.EnqueueRun(ctx, tx, r.ID)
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
		if err := q.LockConversationRow(ctx, conv.ID); err != nil {
			return err
		}
		cancelled, err := q.CancelQueuedRuns(ctx, query.CancelQueuedRunsParams{ConversationID: conv.ID, UserID: &u.ID})
		if err != nil {
			return err
		}
		for _, r := range cancelled {
			if err := timeline.EmitUser(ctx, tx, r, timeline.UserCancelled, nil); err != nil {
				return err
			}
		}
		running, err := q.RunningRun(ctx, conv.ID)
		if db.NoRows(err) || (err == nil && (running.UserID == nil || *running.UserID != u.ID)) {
			return nil
		}
		if err != nil {
			return err
		}
		return e.notify.Publish(ctx, tx, notify.Abort, running.ID)
	})
}
