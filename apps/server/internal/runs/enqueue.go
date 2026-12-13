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
	"orvia/internal/events"
	"orvia/internal/feishu"
	"orvia/internal/platform/apperr"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
	"orvia/internal/platform/notify"
	"orvia/internal/platform/queue"
)

type Source struct {
	// 来源类型：feishu | web | scheduled
	Type        string              `json:"type"`
	AppID       string              `json:"appId,omitempty"`
	ChatID      string              `json:"chatId,omitempty"`
	MessageID   string              `json:"messageId,omitempty"`
	TaskID      string              `json:"taskId,omitempty"`
	Attachments []feishu.Attachment `json:"attachments,omitempty"`
	Uploads     []string            `json:"uploads,omitempty"`
}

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
	ch, err := e.q.EnabledFeishuChannel(ctx, m.AppID)
	if db.NoRows(err) {
		slog.Warn("no enabled channel for Feishu app", "app", m.AppID)
		return nil
	}
	if err != nil {
		return err
	}
	userID, err := e.feishuUser(ctx, ch.TenantID, m.AppID, m.OpenID, m.UnionID)
	if errors.Is(err, errDisabled) {
		_, err := e.feishu.ReplyCard(ctx, m.AppID, m.MessageID, feishu.ReplyCard(feishu.ReplyCardState{Text: disabledText}))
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
		TenantID: ch.TenantID, AgentID: ch.AgentID,
		ChannelID: &ch.ID, Kind: kind, ExternalID: &m.ChatID, UserID: owner,
	})
	if err != nil {
		return err
	}
	if kind == "feishu_group" && conv.Title == nil {
		if name := e.feishu.ChatName(ctx, m.AppID, m.ChatID); name != "" {
			_ = e.q.SetConversationTitle(ctx, query.SetConversationTitleParams{ID: conv.ID, Title: &name})
		}
	}

	source, _ := json.Marshal(Source{Type: "feishu", AppID: m.AppID, ChatID: m.ChatID, MessageID: m.MessageID, Attachments: m.Attachments})
	unsupported := m.Unsupported || m.Text == ""
	var runID string
	err = db.Tx(ctx, e.pool, func(tx pgx.Tx) error {
		q := query.New(tx)
		status, errMsg := "queued", (*string)(nil)
		if unsupported {
			s := "unsupported message"
			status, errMsg = "failed", &s
		}
		id, err := q.InsertFeishuRun(ctx, query.InsertFeishuRunParams{
			TenantID: ch.TenantID, ConversationID: conv.ID, AgentID: conv.AgentID,
			UserID: &userID, Prompt: m.Text, Source: source, ExternalMessageID: &m.MessageID, Status: status, Error: errMsg,
		})
		if db.NoRows(err) {
			return nil // 同一条飞书事件的重复投递，幂等忽略
		}
		if err != nil {
			return err
		}
		runID = id
		if unsupported {
			return nil
		}
		if err := e.userEvent(ctx, tx, ch.TenantID, conv.ID, runID, m.Text, "feishu", userID, ""); err != nil {
			return err
		}
		return e.queue.EnqueueRun(ctx, tx, runID)
	})
	if err != nil || runID == "" {
		return err
	}
	if unsupported {
		text := "请直接在消息里写上你的问题。"
		if m.Unsupported {
			text = "暂时只能看懂文字、图片和文件消息。"
		}
		_, err := e.feishu.ReplyCard(ctx, m.AppID, m.MessageID, feishu.ReplyCard(feishu.ReplyCardState{Text: text}))
		return err
	}
	return nil
}

var whitespace = regexp.MustCompile(`\s+`)

// errDisabled 表示发消息的人对应的成员已停用：不记 run，回复一句说明。
var errDisabled = errors.New("member is disabled")

const disabledText = "你的账号已停用，暂时不能使用。有问题请联系管理员。"

var ErrScheduled = errors.New("这是定时任务的运行记录，不能在这里发消息")

// 处理网页端发送的消息：网页会话直接在网页运行并回复；若目标为飞书会话，机器人会先代发一条消息到飞书群/单聊，再按飞书消息流程回复，保证两端聊天记录一致。
// 若会话不属于当前用户，返回空 runID。
func (e *Enqueuer) EnqueueWeb(ctx context.Context, u *auth.User, conversationID, text string, fileIDs []string) (string, error) {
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
	source := Source{Type: "web"}
	var externalID *string
	if conv.Kind != "web" {
		if conv.ChannelID == nil || conv.ExternalID == nil {
			return "", errors.New("这个飞书入口已停用")
		}
		ch, err := e.q.ChannelApp(ctx, *conv.ChannelID)
		if err != nil || !ch.Enabled {
			return "", errors.New("这个飞书入口已停用")
		}
		mirrored := "（来自网页）" + text
		if conv.Kind == "feishu_group" {
			mirrored = u.Name + "（来自网页）：" + text
		}
		messageID, err := e.feishu.SendText(ctx, ch.AppID, "chat_id", *conv.ExternalID, mirrored)
		if err != nil {
			return "", err
		}
		source = Source{Type: "feishu", AppID: ch.AppID, ChatID: *conv.ExternalID, MessageID: messageID}
		externalID = &messageID
	}
	source.Uploads = fileIDs
	rawSource, _ := json.Marshal(source)

	var runID string
	err = db.Tx(ctx, e.pool, func(tx pgx.Tx) error {
		q := query.New(tx)
		var err error
		if runID, err = q.InsertRun(ctx, query.InsertRunParams{
			TenantID: conv.TenantID, ConversationID: conv.ID, AgentID: conv.AgentID,
			UserID: &u.ID, Prompt: text, Source: rawSource, ExternalMessageID: externalID,
		}); err != nil {
			return err
		}
		attached := make([]map[string]any, len(files))
		for i, f := range files {
			attached[i] = map[string]any{"id": f.ID, "name": f.Name, "size": f.Size}
		}
		if _, err := events.Emit(ctx, tx, conv.TenantID, conv.ID, &runID, "user",
			map[string]any{"text": shown, "name": u.Name, "userId": u.ID, "via": "web", "files": attached}); err != nil {
			return err
		}
		if err := q.TouchConversation(ctx, conv.ID); err != nil {
			return err
		}
		if conv.Title == nil && conv.Kind == "web" {
			title := []rune(whitespace.ReplaceAllString(text, " "))
			t := string(title[:min(len(title), 40)])
			if err := q.SetConversationTitle(ctx, query.SetConversationTitleParams{ID: conv.ID, Title: &t}); err != nil {
				return err
			}
		}
		return e.queue.EnqueueRun(ctx, tx, runID)
	})
	return runID, err
}

func (e *Enqueuer) userEvent(ctx context.Context, tx query.DBTX, tenantID, convID, runID, text, via, userID, name string) error {
	if name == "" {
		name, _ = query.New(tx).UserName(ctx, userID)
		if name == "" {
			name = feishu.UnknownName
		}
	}
	_, err := events.Emit(ctx, tx, tenantID, convID, &runID, "user", map[string]any{"text": text, "name": name, "userId": userID, "via": via})
	return err
}

func (e *Enqueuer) Abort(ctx context.Context, userID, runID string) (bool, error) {
	run, err := e.q.UserRun(ctx, query.UserRunParams{ID: runID, UserID: &userID})
	if db.NoRows(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if run.Status == "merged" && run.MergedInto != nil {
		// 已被合并进正在进行的回复中：中止它即转为中止对应的主运行。
		runID = *run.MergedInto
	}
	if run.Status == "queued" {
		stopped := false
		err := db.Tx(ctx, e.pool, func(tx pgx.Tx) error {
			n, err := query.New(tx).AbortQueuedRun(ctx, runID)
			if err != nil || n == 0 {
				return err
			}
			stopped = true
			_, err = events.Emit(ctx, tx, run.TenantID, run.ConversationID, &runID, "run_end", map[string]any{"aborted": true})
			return err
		})
		if err != nil || stopped {
			return true, err
		}
	}
	return true, e.notify.Publish(ctx, e.pool, notify.Abort, runID)
}

func (e *Enqueuer) feishuUser(ctx context.Context, tenantID, appID, openID, unionID string) (string, error) {
	found, err := e.q.IdentityByOpenID(ctx, query.IdentityByOpenIDParams{AppID: appID, ExternalID: openID})
	if err == nil && found.Status != "active" {
		return "", errDisabled
	}
	if err == nil {
		// 之前建号时尚未拿到通讯录权限，后续授权后再收到消息时顺便补全姓名。
		if found.Name == feishu.UnknownName {
			if n := e.feishu.UserName(ctx, appID, openID); n != "" {
				_ = e.q.SetUserName(ctx, query.SetUserNameParams{ID: found.UserID, Name: n})
			}
		}
		return found.UserID, nil
	}
	if !db.NoRows(err) {
		return "", err
	}
	name := e.feishu.UserName(ctx, appID, openID)
	if name == "" {
		name = feishu.UnknownName
	}
	id, err := feishu.CreateLinkedUser(ctx, e.pool, tenantID, appID, openID, unionID, name)
	if db.UniqueViolation(err) {
		// 同一用户的另一条消息并发先创建了账号，直接回查已有记录即可。
		found, err := e.q.IdentityByOpenID(ctx, query.IdentityByOpenIDParams{AppID: appID, ExternalID: openID})
		if err == nil && found.Status != "active" {
			return "", errDisabled
		}
		return found.UserID, err
	}
	return id, err
}
