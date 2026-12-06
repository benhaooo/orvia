package feishu

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"orvia/internal/platform/config"
	"orvia/internal/platform/crypto"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
	"orvia/internal/platform/notify"
)

// App is a configured Feishu app (a row of channels, secret decrypted).
type App struct {
	AppID     string
	AppSecret string
	Edition   string
	// UserScopes are requested when an employee authorizes (space separated).
	UserScopes string
	ChannelID  string
	TenantID   string
	Enabled    bool
}

// ChannelSettings is channels.settings for a Feishu app.
type ChannelSettings struct {
	Edition    string   `json:"edition,omitempty"`
	UserScopes []string `json:"userScopes,omitempty"`
}

const memberCacheTTL = 5 * time.Minute

// Chat is a group chat the bot is in.
type Chat struct {
	ChatID string
	Name   string
}

// Service holds API clients for the tenant's Feishu apps. Apps live in the channels table and are cached here;
// when an admin changes one, every process reloads (notify.Channels).
type Service struct {
	q    *query.Queries
	box  *crypto.Box
	cfg  *config.Config

	mu        sync.RWMutex
	registry  map[string]*App
	clients   map[string]*Client
	botIDs    map[string]string
	listeners []func()

	cacheMu       sync.Mutex
	contactDenied map[string]time.Time
	members       map[string]cached[map[string]bool]
	chats         map[string]cached[[]Chat]
}

type cached[T any] struct {
	value T
	until time.Time
}

func NewService(pool *db.Pool, box *crypto.Box, cfg *config.Config) *Service {
	return &Service{
		q: query.New(pool), box: box, cfg: cfg,
		registry: map[string]*App{}, clients: map[string]*Client{}, botIDs: map[string]string{},
		contactDenied: map[string]time.Time{}, members: map[string]cached[map[string]bool]{}, chats: map[string]cached[[]Chat]{},
	}
}

// DefaultUserScopes are requested when an app's settings don't say.
func (s *Service) DefaultUserScopes() []string { return s.cfg.Feishu.UserScopes }

// Start follows configuration changes and loads the apps. A worker can start before any gateway has migrated the
// database, so loading is retried until it works.
func (s *Service) Start(ctx context.Context, hub *notify.Hub) {
	hub.Subscribe(notify.Channels, func(string) {
		go func() {
			if err := s.Reload(context.Background()); err != nil {
				slog.Error("reload Feishu apps", "err", err)
			}
		}()
	})
	for attempt := 1; ctx.Err() == nil; attempt++ {
		err := s.Reload(ctx)
		if err == nil {
			return
		}
		if attempt == 1 {
			slog.Warn("could not load Feishu apps yet, retrying", "err", err)
		}
		select {
		case <-time.After(min(time.Duration(attempt)*2*time.Second, 30*time.Second)):
		case <-ctx.Done():
		}
	}
}

// Reload re-reads the apps; clients of changed apps are rebuilt, and listeners (the long connection) are told.
func (s *Service) Reload(ctx context.Context) error {
	rows, err := s.q.FeishuChannels(ctx)
	if err != nil {
		return err
	}
	next := map[string]*App{}
	for _, r := range rows {
		a := App{ChannelID: r.ID, TenantID: r.TenantID, AppID: r.AppID, Enabled: r.Enabled}
		var settings ChannelSettings
		_ = json.Unmarshal(r.Settings, &settings)
		switch {
		case r.Secret != nil:
			if a.AppSecret, err = s.box.Decrypt(*r.Secret); err != nil {
				slog.Error("cannot decrypt the Feishu app secret (was SECRET_KEY changed?)", "app", a.AppID)
				continue
			}
		case a.AppID == s.cfg.Feishu.AppID:
			a.AppSecret = s.cfg.Feishu.AppSecret
		}
		if a.AppSecret == "" {
			continue
		}
		a.Edition = settings.Edition
		if a.Edition == "" {
			a.Edition = s.cfg.Edition()
		}
		scopes := settings.UserScopes
		if len(scopes) == 0 {
			scopes = s.DefaultUserScopes()
		}
		a.UserScopes = strings.Join(scopes, " ")
		next[a.AppID] = &a
	}

	s.mu.Lock()
	for appID, old := range s.registry {
		if now := next[appID]; now == nil || now.AppSecret != old.AppSecret || now.Edition != old.Edition {
			delete(s.clients, appID)
			delete(s.botIDs, appID)
		}
	}
	s.registry = next
	listeners := append([]func(){}, s.listeners...)
	s.mu.Unlock()
	for _, fn := range listeners {
		fn()
	}
	return nil
}

// OnChange is called after the apps changed (in this or another process).
func (s *Service) OnChange(fn func()) {
	s.mu.Lock()
	s.listeners = append(s.listeners, fn)
	s.mu.Unlock()
}

// Apps are the apps that are switched on, for the long connection and sign-in.
func (s *Service) Apps() []*App {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*App
	for _, a := range s.registry {
		if a.Enabled {
			out = append(out, a)
		}
	}
	return out
}

// FirstApp is the app used for web sign-in, or nil.
func (s *Service) FirstApp() *App {
	apps := s.Apps()
	if len(apps) == 0 {
		return nil
	}
	first := apps[0]
	for _, a := range apps[1:] {
		if a.AppID < first.AppID {
			first = a
		}
	}
	return first
}

func (s *Service) App(appID string) (*App, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if a := s.registry[appID]; a != nil {
		return a, nil
	}
	return nil, fmt.Errorf("Feishu app %s is not configured", appID)
}

func (s *Service) Hosts(appID string) Hosts {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if a := s.registry[appID]; a != nil {
		return HostsFor(a.Edition)
	}
	return HostsFor("feishu")
}

func (s *Service) Client(appID string) (*Client, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c := s.clients[appID]; c != nil {
		return c, nil
	}
	a := s.registry[appID]
	if a == nil {
		return nil, fmt.Errorf("Feishu app %s is not configured", appID)
	}
	c := NewClient(a.AppID, a.AppSecret, a.Edition)
	s.clients[appID] = c
	return c, nil
}

// Bot is the bot behind an app.
type Bot struct {
	Name      string  `json:"name"`
	AvatarURL *string `json:"avatarUrl"`
	OpenID    string  `json:"openId"`
}

// Probe checks credentials without saving them: the bot's name, avatar and open_id, or why it failed.
func Probe(ctx context.Context, appID, appSecret, edition string) (*Bot, error) {
	return botInfo(ctx, NewClient(appID, appSecret, edition))
}

func botInfo(ctx context.Context, c *Client) (*Bot, error) {
	var out struct {
		Bot *struct {
			OpenID    string `json:"open_id"`
			AppName   string `json:"app_name"`
			AvatarURL string `json:"avatar_url"`
		} `json:"bot"`
	}
	if err := c.Do(ctx, Call{Method: http.MethodGet, Path: "/open-apis/bot/v3/info"}, &out); err != nil {
		return nil, err
	}
	if out.Bot == nil {
		return nil, fmt.Errorf("应用没有开启机器人能力")
	}
	b := &Bot{Name: out.Bot.AppName, OpenID: out.Bot.OpenID}
	if out.Bot.AvatarURL != "" {
		b.AvatarURL = &out.Bot.AvatarURL
	}
	return b, nil
}

// BotOpenID is the bot's own open_id, to tell whether a group message @-mentions it.
func (s *Service) BotOpenID(ctx context.Context, appID string) (string, error) {
	s.mu.RLock()
	id := s.botIDs[appID]
	s.mu.RUnlock()
	if id != "" {
		return id, nil
	}
	c, err := s.Client(appID)
	if err != nil {
		return "", err
	}
	b, err := botInfo(ctx, c)
	if err != nil {
		return "", err
	}
	slog.Info("bot info", "bot", b.Name, "app", appID, "openId", b.OpenID)
	s.mu.Lock()
	s.botIDs[appID] = b.OpenID
	s.mu.Unlock()
	return b.OpenID, nil
}

type messageIDResponse struct {
	Data struct {
		MessageID string `json:"message_id"`
	} `json:"data"`
}

// ReplyCard replies to a message with an interactive card; returns the new message id.
func (s *Service) ReplyCard(ctx context.Context, appID, messageID, card string) (string, error) {
	c, err := s.Client(appID)
	if err != nil {
		return "", err
	}
	var out messageIDResponse
	err = c.Do(ctx, Call{Method: http.MethodPost, Path: "/open-apis/im/v1/messages/" + url.PathEscape(messageID) + "/reply",
		Body: map[string]string{"msg_type": "interactive", "content": card}}, &out)
	return out.Data.MessageID, err
}

// Send sends a message to a chat (chat_id) or a person (open_id); returns the new message id.
func (s *Service) Send(ctx context.Context, appID, toType, toID, msgType, content string) (string, error) {
	c, err := s.Client(appID)
	if err != nil {
		return "", err
	}
	var out messageIDResponse
	err = c.Do(ctx, Call{Method: http.MethodPost, Path: "/open-apis/im/v1/messages", Query: url.Values{"receive_id_type": {toType}},
		Body: map[string]string{"receive_id": toID, "msg_type": msgType, "content": content}}, &out)
	return out.Data.MessageID, err
}

// SendText sends plain text.
func (s *Service) SendText(ctx context.Context, appID, toType, toID, text string) (string, error) {
	content, _ := json.Marshal(map[string]string{"text": text})
	return s.Send(ctx, appID, toType, toID, "text", string(content))
}

// PatchCard replaces the content of a card sent earlier.
func (s *Service) PatchCard(ctx context.Context, appID, messageID, card string) error {
	c, err := s.Client(appID)
	if err != nil {
		return err
	}
	return c.Do(ctx, Call{Method: http.MethodPatch, Path: "/open-apis/im/v1/messages/" + url.PathEscape(messageID), Body: map[string]string{"content": card}}, nil)
}

// React puts an emoji reply (e.g. "OK") on a message. Needs im:message.reactions:write_only.
func (s *Service) React(ctx context.Context, appID, messageID, emoji string) error {
	c, err := s.Client(appID)
	if err != nil {
		return err
	}
	return c.Do(ctx, Call{Method: http.MethodPost, Path: "/open-apis/im/v1/messages/" + url.PathEscape(messageID) + "/reactions",
		Body: map[string]any{"reaction_type": map[string]string{"emoji_type": emoji}}}, nil)
}

// BotChats are the group chats the bot is in, cached briefly.
func (s *Service) BotChats(ctx context.Context, appID string) []Chat {
	s.cacheMu.Lock()
	hit, ok := s.chats[appID]
	s.cacheMu.Unlock()
	if ok && time.Now().Before(hit.until) {
		return hit.value
	}
	c, err := s.Client(appID)
	var items []struct {
		ChatID string `json:"chat_id"`
		Name   string `json:"name"`
	}
	if err == nil {
		items, err = ListAll[struct {
			ChatID string `json:"chat_id"`
			Name   string `json:"name"`
		}](ctx, c, Call{Method: http.MethodGet, Path: "/open-apis/im/v1/chats", Query: url.Values{"page_size": {"100"}}}, 0)
	}
	if err != nil {
		slog.Warn("bot chats", "err", err)
		return hit.value
	}
	chats := make([]Chat, 0, len(items))
	for _, it := range items {
		if it.ChatID != "" {
			chats = append(chats, Chat{ChatID: it.ChatID, Name: it.Name})
		}
	}
	s.cacheMu.Lock()
	s.chats[appID] = cached[[]Chat]{chats, time.Now().Add(memberCacheTTL)}
	s.cacheMu.Unlock()
	return chats
}

// ChatName is the name of a group chat the bot is in, or "".
func (s *Service) ChatName(ctx context.Context, appID, chatID string) string {
	c, err := s.Client(appID)
	if err != nil {
		return ""
	}
	var out struct {
		Data struct {
			Name string `json:"name"`
		} `json:"data"`
	}
	if err := c.Do(ctx, Call{Method: http.MethodGet, Path: "/open-apis/im/v1/chats/" + url.PathEscape(chatID)}, &out); err != nil {
		slog.Warn("chat name", "chat", chatID, "err", err)
		return ""
	}
	return out.Data.Name
}

// ChatMembers are the open_ids of a group's members, cached briefly. They decide who may read and post to the group
// from the web, so a person who leaves the group loses access within the cache window. ok is false when the list
// can't be read.
func (s *Service) ChatMembers(ctx context.Context, appID, chatID string) (members map[string]bool, ok bool) {
	key := appID + ":" + chatID
	s.cacheMu.Lock()
	hit, found := s.members[key]
	s.cacheMu.Unlock()
	if found && time.Now().Before(hit.until) {
		return hit.value, true
	}
	c, err := s.Client(appID)
	var items []struct {
		MemberID string `json:"member_id"`
	}
	if err == nil {
		items, err = ListAll[struct {
			MemberID string `json:"member_id"`
		}](ctx, c, Call{Method: http.MethodGet, Path: "/open-apis/im/v1/chats/" + url.PathEscape(chatID) + "/members",
			Query: url.Values{"member_id_type": {"open_id"}, "page_size": {"100"}}}, 0)
	}
	if err != nil {
		slog.Warn("chat members", "chat", chatID, "err", err)
		return nil, false
	}
	members = map[string]bool{}
	for _, m := range items {
		if m.MemberID != "" {
			members[m.MemberID] = true
		}
	}
	s.cacheMu.Lock()
	s.members[key] = cached[map[string]bool]{members, time.Now().Add(memberCacheTTL)}
	s.cacheMu.Unlock()
	return members, true
}

// UserName is the display name of a user (needs the contact permission; "" without it).
func (s *Service) UserName(ctx context.Context, appID, openID string) string {
	// Without the permission every call fails; don't retry (and log) on every message.
	s.cacheMu.Lock()
	denied := time.Now().Before(s.contactDenied[appID])
	s.cacheMu.Unlock()
	if denied {
		return ""
	}
	c, err := s.Client(appID)
	if err != nil {
		return ""
	}
	var out struct {
		Data struct {
			User struct {
				Name string `json:"name"`
			} `json:"user"`
		} `json:"data"`
	}
	err = c.Do(ctx, Call{Method: http.MethodGet, Path: "/open-apis/contact/v3/users/" + url.PathEscape(openID), Query: url.Values{"user_id_type": {"open_id"}}}, &out)
	if Code(err) == 99991672 {
		s.cacheMu.Lock()
		s.contactDenied[appID] = time.Now().Add(10 * time.Minute)
		s.cacheMu.Unlock()
		slog.Warn("no contact permission; names show as 飞书用户 until the employee authorizes the bot")
	}
	if err != nil {
		return ""
	}
	return out.Data.User.Name
}
