package feishu

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"sync"
	"time"

	"orvia/internal/platform/config"
	"orvia/internal/platform/crypto"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
	"orvia/internal/platform/notify"
)

type App struct {
	AppID     string
	AppSecret string
	Edition   string
	ChannelID string
	Enabled   bool
}

// 对应 channels.settings 中的飞书应用配置；员工授权 scope 不存此处，而是由已启用的飞书工具动态决定（见 ScopesFor）。
type ChannelSettings struct {
	Edition string `json:"edition,omitempty"`
}

const memberCacheTTL = 5 * time.Minute

type Chat struct {
	ChatID string
	Name   string
}

// 维护本部署唯一的飞书应用（channels 中 type = 'feishu' 最多一行）及其 API 客户端缓存；管理员修改后通过 notify.Channels 通知各进程重载。
type Service struct {
	q   *query.Queries
	box *crypto.Box
	cfg *config.Config

	mu        sync.RWMutex
	app       *App
	client    *Client
	botID     string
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
		contactDenied: map[string]time.Time{}, members: map[string]cached[map[string]bool]{}, chats: map[string]cached[[]Chat]{},
	}
}

// 订阅配置变更并加载飞书应用；worker 可能先于已完成数据库迁移的 gateway 启动，因此初始加载失败时会持续重试直至成功。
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

func (s *Service) Reload(ctx context.Context) error {
	next, err := s.load(ctx)
	if err != nil {
		return err
	}
	s.mu.Lock()
	if old := s.app; old == nil || next == nil || next.AppID != old.AppID || next.AppSecret != old.AppSecret || next.Edition != old.Edition {
		s.client, s.botID = nil, ""
	}
	s.app = next
	listeners := append([]func(){}, s.listeners...)
	s.mu.Unlock()
	for _, fn := range listeners {
		fn()
	}
	return nil
}

func (s *Service) OnChange(fn func()) {
	s.mu.Lock()
	s.listeners = append(s.listeners, fn)
	s.mu.Unlock()
}

// load 读取库中的飞书应用；未接入或密钥不可用时返回 nil。
func (s *Service) load(ctx context.Context) (*App, error) {
	r, err := s.q.FeishuChannel(ctx)
	if db.NoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	a := App{ChannelID: r.ID, AppID: r.AppID, Enabled: r.Enabled}
	var settings ChannelSettings
	_ = json.Unmarshal(r.Settings, &settings)
	switch {
	case r.Secret != nil:
		secret, derr := s.box.Decrypt(*r.Secret)
		if derr != nil {
			slog.Error("cannot decrypt the Feishu app secret (was SECRET_KEY changed?)", "app", a.AppID)
			return nil, nil //nolint:nilerr // 解不开时按未接入处理，不让重载失败，否则接入层启动会一直重试
		}
		a.AppSecret = secret
	case a.AppID == s.cfg.Feishu.AppID:
		a.AppSecret = s.cfg.Feishu.AppSecret
	}
	if a.AppSecret == "" {
		return nil, nil
	}
	a.Edition = settings.Edition
	if a.Edition == "" {
		a.Edition = s.cfg.Edition()
	}
	return &a, nil
}

var ErrNotConfigured = errors.New("企业没有接入飞书")

// Current 返回已启用的飞书应用；未接入或已停用时返回 ErrNotConfigured。
func (s *Service) Current() (*App, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.app == nil || !s.app.Enabled {
		return nil, ErrNotConfigured
	}
	return s.app, nil
}

// App 返回 app_id 与已接入应用一致的配置（不论是否启用），用于核对回调、事件与授权 state 中携带的应用。
func (s *Service) App(appID string) (*App, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.app != nil && s.app.AppID == appID {
		return s.app, nil
	}
	return nil, fmt.Errorf("feishu app %s is not configured", appID)
}

func (s *Service) Hosts(appID string) Hosts {
	if a, err := s.App(appID); err == nil {
		return HostsFor(a.Edition)
	}
	return HostsFor("feishu")
}

func (s *Service) Client(appID string) (*Client, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.app == nil || s.app.AppID != appID {
		return nil, fmt.Errorf("feishu app %s is not configured: %w", appID, ErrNotConfigured)
	}
	if s.client == nil {
		s.client = NewClient(s.app.AppID, s.app.AppSecret, s.app.Edition)
	}
	return s.client, nil
}

type Bot struct {
	Name      string  `json:"name"`
	AvatarURL *string `json:"avatarUrl"`
	OpenID    string  `json:"openId"`
}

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
		return nil, errors.New("应用没有开启机器人能力")
	}
	b := &Bot{Name: out.Bot.AppName, OpenID: out.Bot.OpenID}
	if out.Bot.AvatarURL != "" {
		b.AvatarURL = &out.Bot.AvatarURL
	}
	return b, nil
}

func (s *Service) BotOpenID(ctx context.Context, appID string) (string, error) {
	s.mu.RLock()
	id := ""
	if s.app != nil && s.app.AppID == appID {
		id = s.botID
	}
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
	if s.app != nil && s.app.AppID == appID {
		s.botID = b.OpenID
	}
	s.mu.Unlock()
	return b.OpenID, nil
}

type messageIDResponse struct {
	Data struct {
		MessageID string `json:"message_id"`
	} `json:"data"`
}

// withUUID 给发送、回复请求带上去重键：飞书对相同 uuid 的请求 1 小时内至多成功发送一条消息（最长 50 字符），
// 但没有说明重复请求返回什么，所以调用方不能依赖重复请求返回的 message_id。uuid 为空表示不去重。
func withUUID(body map[string]string, uuid string) map[string]string {
	if uuid != "" {
		body["uuid"] = uuid
	}
	return body
}

func (s *Service) ReplyCard(ctx context.Context, appID, messageID, card, uuid string) (string, error) {
	return s.reply(ctx, appID, messageID, "interactive", card, uuid)
}

func (s *Service) reply(ctx context.Context, appID, messageID, msgType, content, uuid string) (string, error) {
	c, err := s.Client(appID)
	if err != nil {
		return "", err
	}
	var out messageIDResponse
	err = c.Do(ctx, Call{
		Method: http.MethodPost, Path: "/open-apis/im/v1/messages/" + url.PathEscape(messageID) + "/reply",
		Body: withUUID(map[string]string{"msg_type": msgType, "content": content}, uuid),
	}, &out)
	return out.Data.MessageID, err
}

func (s *Service) Send(ctx context.Context, appID, toType, toID, msgType, content, uuid string) (string, error) {
	c, err := s.Client(appID)
	if err != nil {
		return "", err
	}
	var out messageIDResponse
	err = c.Do(ctx, Call{
		Method: http.MethodPost, Path: "/open-apis/im/v1/messages", Query: url.Values{"receive_id_type": {toType}},
		Body: withUUID(map[string]string{"receive_id": toID, "msg_type": msgType, "content": content}, uuid),
	}, &out)
	return out.Data.MessageID, err
}

func (s *Service) SendText(ctx context.Context, appID, toType, toID, text string) (string, error) {
	content, _ := json.Marshal(map[string]string{"text": text})
	return s.Send(ctx, appID, toType, toID, "text", string(content), "")
}

func (s *Service) PatchCard(ctx context.Context, appID, messageID, card string) error {
	c, err := s.Client(appID)
	if err != nil {
		return err
	}
	return c.Do(ctx, Call{Method: http.MethodPatch, Path: "/open-apis/im/v1/messages/" + url.PathEscape(messageID), Body: map[string]string{"content": card}}, nil)
}

// 为指定消息添加表情回复（如 "OK"），需要 im:message.reactions:write_only 权限。
func (s *Service) React(ctx context.Context, appID, messageID, emoji string) error {
	c, err := s.Client(appID)
	if err != nil {
		return err
	}
	return c.Do(ctx, Call{
		Method: http.MethodPost, Path: "/open-apis/im/v1/messages/" + url.PathEscape(messageID) + "/reactions",
		Body: map[string]any{"reaction_type": map[string]string{"emoji_type": emoji}},
	}, nil)
}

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

// 短暂缓存群成员 open_id 集合，用于校验谁能从网页端读取或在该群发言；退群成员会在缓存过期后失去访问权限。
// 无法读取成员列表时 ok 返回 false。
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
		}](ctx, c, Call{
			Method: http.MethodGet, Path: "/open-apis/im/v1/chats/" + url.PathEscape(chatID) + "/members",
			Query: url.Values{"member_id_type": {"open_id"}, "page_size": {"100"}},
		}, 0)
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

// 查询用户展示名称；需要通讯录权限，无权限时返回空字符串。
func (s *Service) UserName(ctx context.Context, appID, openID string) string {
	// 若缺少通讯录权限，每次调用都会失败；临时记录拒绝状态，避免每条消息都重复请求和刷警告日志。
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
