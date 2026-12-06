// Package runs turns messages into runs and executes them: the gateway records a run and queues it in one
// transaction; a worker runs the agent and sends progress and the answer where the message came from.
package runs

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"orvia/internal/platform/apperr"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"

	"orvia/internal/access"
	"orvia/internal/auth"
	"orvia/internal/events"
	"orvia/internal/feishu"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
	"orvia/internal/platform/notify"
	"orvia/internal/platform/queue"
)

// Source is where a run came from and where its reply goes (runs.source).
type Source struct {
	// feishu | web | scheduled
	Type      string `json:"type"`
	AppID     string `json:"appId,omitempty"`
	ChatID    string `json:"chatId,omitempty"`
	MessageID string `json:"messageId,omitempty"`
	TaskID    string `json:"taskId,omitempty"`
	// Attachments of the Feishu message; the worker downloads them into the sandbox.
	Attachments []feishu.Attachment `json:"attachments,omitempty"`
	// Uploads are files attached on the web (already in the file library), by id.
	Uploads []string `json:"uploads,omitempty"`
}

// Enqueuer records runs and queues them. Gateway side.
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

// EnqueueFeishu handles a message to the bot: who sent it, in which conversation, record the run, queue it.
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
	if err != nil {
		return err
	}
	kind := "feishu_p2p"
	var owner *string
	if m.ChatType == "group" {
		kind = "feishu_group"
	} else {
		// A direct chat belongs to that person (who may also open it on the web); a group belongs to its members.
		owner = &userID
	}
	conv, err := e.q.UpsertFeishuConversation(ctx, query.UpsertFeishuConversationParams{TenantID: ch.TenantID, AgentID: ch.AgentID,
		ChannelID: &ch.ID, Kind: kind, ExternalID: &m.ChatID, UserID: owner})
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
		id, err := q.InsertFeishuRun(ctx, query.InsertFeishuRunParams{TenantID: ch.TenantID, ConversationID: conv.ID, AgentID: conv.AgentID,
			UserID: &userID, Prompt: m.Text, Source: source, ExternalMessageID: &m.MessageID, Status: status, Error: errMsg})
		if db.NoRows(err) {
			return nil // the same event delivered again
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

// ErrScheduled: a task's history can't take messages.
var ErrScheduled = fmt.Errorf("这是定时任务的运行记录，不能在这里发消息")

// EnqueueWeb handles a message typed in the web UI. In a web conversation it runs and replies on the web. In a
// Feishu conversation the bot first posts it into the Feishu chat on the sender's behalf, then the run replies
// there like any Feishu message, so the chat looks the same from both sides. "" when the conversation isn't theirs.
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
			return "", fmt.Errorf("这个飞书入口已停用")
		}
		ch, err := e.q.ChannelApp(ctx, *conv.ChannelID)
		if err != nil || !ch.Enabled {
			return "", fmt.Errorf("这个飞书入口已停用")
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
		if runID, err = q.InsertRun(ctx, query.InsertRunParams{TenantID: conv.TenantID, ConversationID: conv.ID, AgentID: conv.AgentID,
			UserID: &u.ID, Prompt: text, Source: rawSource, ExternalMessageID: externalID}); err != nil {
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

// userEvent is the "user said …" event the web shows, with who said it (group chats have many speakers).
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

// Abort stops a run: a queued one never starts; a running one (or the one a message was taken into) is stopped by
// whichever worker has it.
func (e *Enqueuer) Abort(ctx context.Context, userID, runID string) (bool, error) {
	run, err := e.q.UserRun(ctx, query.UserRunParams{ID: runID, UserID: &userID})
	if db.NoRows(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if run.Status == "merged" && run.MergedInto != nil {
		// Taken into the reply going on: stopping it stops that reply.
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

// feishuUser is our user for a Feishu account, created on first contact.
func (e *Enqueuer) feishuUser(ctx context.Context, tenantID, appID, openID, unionID string) (string, error) {
	found, err := e.q.IdentityByOpenID(ctx, query.IdentityByOpenIDParams{AppID: appID, ExternalID: openID})
	if err == nil {
		// Created before we could read names (permission granted later): try again.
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
		// Another message from the same person got there first.
		found, err := e.q.IdentityByOpenID(ctx, query.IdentityByOpenIDParams{AppID: appID, ExternalID: openID})
		return found.UserID, err
	}
	return id, err
}
