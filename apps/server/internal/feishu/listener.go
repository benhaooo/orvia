package feishu

import (
	"context"
	"encoding/json"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	lark "github.com/larksuite/oapi-sdk-go/v3"
	larkcore "github.com/larksuite/oapi-sdk-go/v3/core"
	"github.com/larksuite/oapi-sdk-go/v3/event/dispatcher"
	"github.com/larksuite/oapi-sdk-go/v3/event/dispatcher/callback"
	larkim "github.com/larksuite/oapi-sdk-go/v3/service/im/v1"
	larkws "github.com/larksuite/oapi-sdk-go/v3/ws"

	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
)

// Inbound is a message someone sent the bot.
type Inbound struct {
	AppID    string
	ChatID   string
	ChatType string // p2p | group
	// MessageID is the platform message id; redelivered events carry the same one.
	MessageID string
	OpenID    string
	UnionID   string
	Text      string
	// Attachments: a file or picture sent to the bot in a private chat.
	Attachments []Attachment
	// Unsupported: a message type we can't read yet (audio, stickers, ...).
	Unsupported bool
}

// MessageHandler turns messages into runs.
type MessageHandler interface {
	EnqueueFeishu(ctx context.Context, m Inbound) error
}

// CardResponse answers a card button: a toast, and the card re-rendered when the decision was taken.
type CardResponse struct {
	ToastType    string
	ToastContent string
	Card         map[string]any
}

// ActionHandler decides confirmations from card buttons.
type ActionHandler interface {
	DecideFromFeishu(ctx context.Context, appID, actionID, operatorOpenID, decision string) CardResponse
}

// Listener receives Feishu events over the long connection (no public callback URL needed, so it works inside a
// customer's intranet) and turns bot messages into queued runs. Handlers return fast: the work happens in a worker.
// It follows the configured apps: connects ones switched on, drops ones switched off, reconnects when credentials change.
type Listener struct {
	Feishu   *Service
	Pool     *db.Pool
	Messages MessageHandler
	Actions  ActionHandler

	mu      sync.Mutex
	sockets map[string]*socket
	syncMu  sync.Mutex
}

type socket struct {
	ws      *larkws.Client
	secret  string
	edition string
	state   string
	cancel  context.CancelFunc
}

// Run holds the connections until ctx ends, reporting their status every 30 s.
func (l *Listener) Run(ctx context.Context) {
	l.sockets = map[string]*socket{}
	l.Feishu.OnChange(func() { go l.sync(ctx) })
	l.sync(ctx)
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			l.mu.Lock()
			for _, s := range l.sockets {
				s.cancel()
				s.ws.Close()
			}
			l.mu.Unlock()
			return
		case <-t.C:
			l.report(ctx)
		}
	}
}

// sync brings the connections in line with the configured apps. Serialized: changes can arrive back to back.
func (l *Listener) sync(ctx context.Context) {
	l.syncMu.Lock()
	defer l.syncMu.Unlock()
	want := map[string]*App{}
	for _, a := range l.Feishu.Apps() {
		want[a.AppID] = a
	}
	l.mu.Lock()
	for appID, s := range l.sockets {
		if a := want[appID]; a == nil || a.AppSecret != s.secret || a.Edition != s.edition {
			s.cancel()
			s.ws.Close()
			delete(l.sockets, appID)
			l.status(ctx, appID, "idle", "")
			slog.Info("long connection closed", "app", appID)
		}
	}
	l.mu.Unlock()
	for _, a := range want {
		l.mu.Lock()
		_, has := l.sockets[a.AppID]
		l.mu.Unlock()
		if !has {
			l.connect(ctx, a)
		}
	}
	if len(want) == 0 {
		slog.Warn("no Feishu app is configured and switched on; the bot is off")
	}
}

func (l *Listener) connect(parent context.Context, app *App) {
	appID := app.AppID
	ctx, cancel := context.WithCancel(parent)
	s := &socket{secret: app.AppSecret, edition: app.Edition, state: "connecting", cancel: cancel}
	set := func(state, errMsg string) {
		l.mu.Lock()
		s.state = state
		l.mu.Unlock()
		l.status(parent, appID, state, errMsg)
	}

	d := dispatcher.NewEventDispatcher("", "").
		OnP2MessageReceiveV1(func(_ context.Context, e *larkim.P2MessageReceiveV1) error {
			go l.mark(parent, appID)
			// Never let one bad event take down the connection; the work itself is queued.
			go func() {
				defer func() {
					if p := recover(); p != nil {
						slog.Error("message handler crashed", "panic", p)
					}
				}()
				if err := l.onMessage(parent, appID, e); err != nil {
					slog.Error("message", "app", appID, "err", err)
				}
			}()
			return nil
		}).
		// A button on one of our cards. Must answer within 3 s; the answer can show a toast and replace the card.
		OnP2CardActionTrigger(func(cctx context.Context, e *callback.CardActionTriggerEvent) (*callback.CardActionTriggerResponse, error) {
			go l.mark(parent, appID)
			return l.onCardAction(cctx, appID, e), nil
		})

	domain := lark.FeishuBaseUrl
	if app.Edition == "lark" {
		domain = lark.LarkBaseUrl
	}
	s.ws = larkws.NewClient(app.AppID, app.AppSecret,
		larkws.WithEventHandler(d),
		larkws.WithDomain(domain),
		larkws.WithLogLevel(larkcore.LogLevelWarn),
		larkws.WithOnReady(func() { set("connected", "") }),
		larkws.WithOnReconnecting(func() { set("reconnecting", "") }),
		larkws.WithOnReconnected(func() { set("connected", "") }),
		larkws.WithOnError(func(err error) { set("failed", err.Error()) }),
	)
	l.mu.Lock()
	l.sockets[appID] = s
	l.mu.Unlock()
	set("connecting", "")
	go func() {
		if err := s.ws.Start(ctx); err != nil && ctx.Err() == nil {
			set("failed", err.Error())
			slog.Error("long connection stopped", "app", appID, "err", err)
		}
	}()
	slog.Info("long connection started", "app", appID)
	go func() {
		if _, err := l.Feishu.BotOpenID(parent, appID); err != nil {
			slog.Warn("bot info", "app", appID, "err", err)
		}
	}()
}

// report refreshes each connection's status, which also keeps it from going stale.
func (l *Listener) report(ctx context.Context) {
	l.mu.Lock()
	states := map[string]string{}
	for appID, s := range l.sockets {
		states[appID] = s.state
	}
	l.mu.Unlock()
	for appID, st := range states {
		if st == "idle" {
			st = "connecting"
		}
		if err := query.New(l.Pool).RefreshConnectionStatus(ctx, query.RefreshConnectionStatusParams{AppID: appID, State: st}); err != nil {
			slog.Warn("connection status", "err", err)
		}
	}
}

func (l *Listener) status(ctx context.Context, appID, state, errMsg string) {
	err := query.New(l.Pool).WriteConnectionStatus(ctx, query.WriteConnectionStatusParams{AppID: appID, State: state, Error: nullable(errMsg)})
	if err != nil && ctx.Err() == nil {
		slog.Warn("connection status", "err", err)
	}
}

func (l *Listener) mark(ctx context.Context, appID string) {
	if err := query.New(l.Pool).MarkConnectionEvent(ctx, appID); err != nil && ctx.Err() == nil {
		slog.Warn("event status", "err", err)
	}
}

func (l *Listener) onCardAction(ctx context.Context, appID string, e *callback.CardActionTriggerEvent) *callback.CardActionTriggerResponse {
	resp := &callback.CardActionTriggerResponse{}
	if e == nil || e.Event == nil || e.Event.Action == nil || e.Event.Operator == nil {
		return resp
	}
	v := e.Event.Action.Value
	kind, _ := v["orvia"].(string)
	id, _ := v["id"].(string)
	openID := e.Event.Operator.OpenID
	if id == "" || openID == "" || (kind != "confirm" && kind != "cancel") {
		return resp
	}
	slog.Info("card action", "kind", kind, "action", id, "by", openID)
	decision := "cancelled"
	if kind == "confirm" {
		decision = "confirmed"
	}
	r := l.Actions.DecideFromFeishu(ctx, appID, id, openID, decision)
	resp.Toast = &callback.Toast{Type: r.ToastType, Content: r.ToastContent}
	if r.Card != nil {
		resp.Card = &callback.Card{Type: "raw", Data: r.Card}
	}
	return resp
}

func (l *Listener) onMessage(ctx context.Context, appID string, e *larkim.P2MessageReceiveV1) error {
	if e == nil || e.Event == nil || e.Event.Message == nil || e.Event.Sender == nil {
		return nil
	}
	m, sender := e.Event.Message, e.Event.Sender
	openID, unionID := "", ""
	if sender.SenderId != nil {
		openID, unionID = str(sender.SenderId.OpenId), str(sender.SenderId.UnionId)
	}
	slog.Info("message", "id", str(m.MessageId), "chat", str(m.ChatType), "type", str(m.MessageType), "from", openID)
	if str(sender.SenderType) != "user" || openID == "" {
		return nil
	}
	botID, err := l.Feishu.BotOpenID(ctx, appID)
	if err != nil {
		return err
	}
	mentions := make([]mention, 0, len(m.Mentions))
	mentioned := false
	for _, x := range m.Mentions {
		id := ""
		if x.Id != nil {
			id = str(x.Id.OpenId)
		}
		mentions = append(mentions, mention{key: str(x.Key), name: str(x.Name), openID: id})
		if id == botID {
			mentioned = true
		}
	}
	// In groups the bot only answers when @-mentioned (it may also see other messages if it has that permission).
	if str(m.ChatType) == "group" && !mentioned {
		return nil
	}
	text, ok := MessageText(str(m.MessageType), str(m.Content), mentions, botID)
	chatType := "p2p"
	if str(m.ChatType) == "group" {
		chatType = "group"
	}
	var attachments []Attachment
	if a, isFile := attachmentOf(str(m.MessageType), str(m.Content)); isFile {
		attachments, ok = []Attachment{a}, true
		text = "（发来了文件：" + a.Name + "）"
		if a.Kind == "image" {
			text = "（发来了一张图片）"
		}
	} else if ok && str(m.ParentId) != "" {
		// A reply to a file or picture (how a group member hands the bot a file: reply to it and @ the bot).
		a, isFile, err := l.Feishu.RepliedAttachment(ctx, appID, str(m.ParentId))
		if err != nil {
			slog.Warn("replied message", "parent", str(m.ParentId), "err", err)
		}
		if isFile {
			attachments = []Attachment{a}
			if text == "" {
				text = "（请看我回复的这个文件）"
			}
		}
	}
	return l.Messages.EnqueueFeishu(ctx, Inbound{
		AppID: appID, ChatID: str(m.ChatId), ChatType: chatType, MessageID: str(m.MessageId),
		OpenID: openID, UnionID: unionID, Text: text, Attachments: attachments, Unsupported: !ok,
	})
}

type mention struct{ key, name, openID string }

// MessageText is the plain text of a message, with @-mentions written as names and the bot's own mention dropped.
// ok is false for a type we don't read yet.
func MessageText(msgType, content string, mentions []mention, botID string) (text string, ok bool) {
	var body map[string]any
	if json.Unmarshal([]byte(content), &body) != nil {
		return "", false
	}
	switch msgType {
	case "text":
		text, _ = body["text"].(string)
	case "post":
		text = postText(body, "\n", func(n map[string]any) string {
			if n["tag"] == "at" {
				s, _ := n["user_id"].(string) // the mention key, e.g. "@_user_1", resolved below
				return s
			}
			return ""
		})
	default:
		return "", false
	}
	// Longer keys first, so "@_user_10" isn't eaten by "@_user_1".
	sort.Slice(mentions, func(i, j int) bool { return len(mentions[i].key) > len(mentions[j].key) })
	for _, m := range mentions {
		if m.key == "" {
			continue
		}
		repl := "@" + m.name
		if m.openID == botID {
			repl = ""
		}
		text = strings.ReplaceAll(text, m.key, repl)
	}
	return strings.TrimSpace(text), true
}

// postText flattens rich text: { title, content: [[{tag, text|user_id|href}]] }, sometimes nested under a locale key.
func postText(body map[string]any, sep string, at func(map[string]any) string) string {
	post := body
	if _, ok := body["content"]; !ok {
		for _, v := range body {
			if m, ok := v.(map[string]any); ok {
				post = m
				break
			}
		}
	}
	var parts []string
	if t, _ := post["title"].(string); t != "" {
		parts = append(parts, t)
	}
	lines, _ := post["content"].([]any)
	for _, line := range lines {
		nodes, _ := line.([]any)
		var b strings.Builder
		for _, n := range nodes {
			node, _ := n.(map[string]any)
			switch node["tag"] {
			case "text", "a":
				s, _ := node["text"].(string)
				b.WriteString(s)
			case "at":
				b.WriteString(at(node))
			}
		}
		if b.Len() > 0 {
			parts = append(parts, b.String())
		}
	}
	return strings.Join(parts, sep)
}

// PostText is postText for chat history, where mentions carry the user's name.
func PostText(body map[string]any) string {
	return postText(body, " / ", func(n map[string]any) string {
		if name, _ := n["user_name"].(string); name != "" {
			return "@" + name
		}
		s, _ := n["user_id"].(string)
		return s
	})
}

func str(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
