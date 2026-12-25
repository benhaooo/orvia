package feishu

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"orvia/internal/platform/crypto"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
	"orvia/internal/platform/notify"
)

type App struct {
	AppID     string
	AppSecret string
	// feishu（国内版）或 lark（国际版）。
	Edition string
	Enabled bool
}

const (
	memberCacheTTL = 5 * time.Minute
	probeTTL       = time.Minute
	// 同样的授权卡片隔这么久才再发一次，避免短时间内反复打扰员工。
	authCardCooldown = 10 * time.Minute
)

type Chat struct {
	ChatID string
	Name   string
}

// 维护企业唯一的飞书应用（feishu_app 表）及其 API 客户端。所有方法都用当前应用；管理员修改后通过 notify.FeishuApp 通知各进程重载。
//
// 应用可能被换掉，所以从外面带回应用 ID 的四个入口要用 AppID 核对：收到事件、卡片回调、OAuth 的 state、交付任务的参数。
type Service struct {
	q   *query.Queries
	box *crypto.Box

	reloading sync.Mutex
	mu        sync.RWMutex
	state     *appState
	listeners []func()
}

// appState 是应用配置，连同只对它有效的客户端和查询结果。每次重载都换成新的一份，旧应用晚到的结果只会写进旧的那份。
type appState struct {
	app    App
	client *Client

	mu            sync.Mutex
	botID         string
	probe         cached[probe]
	chats         cached[[]Chat]
	members       map[string]cached[map[string]bool]
	contactDenied time.Time
	// 授权卡片上次发出的时间：员工的 open_id 和要授权的系统 → 时间。
	authCardSent map[string]time.Time
}

type cached[T any] struct {
	value T
	until time.Time
}

type probe struct {
	bot *Bot
	err error
}

func NewService(pool *db.Pool, box *crypto.Box) *Service {
	return &Service{q: query.New(pool), box: box}
}

// 订阅配置变更并加载飞书应用；worker 可能先于已完成数据库迁移的 gateway 启动，因此初始加载失败时会持续重试直至成功。
func (s *Service) Start(ctx context.Context, hub *notify.Hub) {
	hub.Subscribe(notify.FeishuApp, func(string) {
		go func() {
			if err := s.Reload(context.Background()); err != nil {
				slog.Error("reload the Feishu app", "err", err)
			}
		}()
	})
	for attempt := 1; ctx.Err() == nil; attempt++ {
		err := s.Reload(ctx)
		if err == nil {
			return
		}
		if attempt == 1 {
			slog.Warn("could not load the Feishu app yet, retrying", "err", err)
		}
		select {
		case <-time.After(min(time.Duration(attempt)*2*time.Second, 30*time.Second)):
		case <-ctx.Done():
		}
	}
}

func (s *Service) Reload(ctx context.Context) error {
	if err := s.reload(ctx); err != nil {
		return err
	}
	s.mu.RLock()
	listeners := slices.Clone(s.listeners)
	s.mu.RUnlock()
	for _, fn := range listeners {
		fn()
	}
	return nil
}

// reload 逐个执行：否则先读到旧配置的一次可能后写入，盖掉新配置。
func (s *Service) reload(ctx context.Context) error {
	s.reloading.Lock()
	defer s.reloading.Unlock()
	app, err := s.load(ctx)
	if err != nil {
		return err
	}
	var next *appState
	if app != nil {
		next = &appState{
			app: *app, client: NewClient(app.AppID, app.AppSecret, app.Edition),
			members: map[string]cached[map[string]bool]{}, authCardSent: map[string]time.Time{},
		}
	}
	s.mu.Lock()
	s.state = next
	s.mu.Unlock()
	return nil
}

func (s *Service) OnChange(fn func()) {
	s.mu.Lock()
	s.listeners = append(s.listeners, fn)
	s.mu.Unlock()
}

// load 读取库中的飞书应用；未接入或密钥不可用时返回 nil。
func (s *Service) load(ctx context.Context) (*App, error) {
	r, err := s.q.FeishuApp(ctx)
	if db.NoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	secret, err := s.box.Decrypt(r.Secret)
	if err != nil {
		slog.Error("cannot decrypt the Feishu app secret (was SECRET_KEY changed?)", "app", r.AppID)
		return nil, nil //nolint:nilerr // 解不开时按未接入处理，不让重载失败，否则接入层启动会一直重试
	}
	return &App{AppID: r.AppID, AppSecret: secret, Edition: r.Edition, Enabled: r.Enabled}, nil
}

var (
	ErrNotConfigured = errors.New("企业没有接入飞书")
	// ErrAppChanged 表示带回来的应用 ID 属于已换掉的应用。
	ErrAppChanged = errors.New("飞书应用已更换")
)

func (s *Service) current() (*appState, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.state == nil {
		return nil, ErrNotConfigured
	}
	return s.state, nil
}

// Current 返回已启用的飞书应用；未接入或已停用时返回 ErrNotConfigured。
func (s *Service) Current() (*App, error) {
	a, err := s.App()
	if err == nil && !a.Enabled {
		return nil, ErrNotConfigured
	}
	return a, err
}

// App 返回已接入的飞书应用，不论是否启用。停用只是不再收消息、不再登录，处理到一半的回复仍要发完。
func (s *Service) App() (*App, error) {
	st, err := s.current()
	if err != nil {
		return nil, err
	}
	return &st.app, nil
}

// AppID 返回当前应用的 ID，没有接入时为空。
func (s *Service) AppID() string {
	a, err := s.App()
	if err != nil {
		return ""
	}
	return a.AppID
}

func (s *Service) Client() (*Client, error) {
	st, err := s.current()
	if err != nil {
		return nil, err
	}
	return st.client, nil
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

// Bot 用当前应用的凭据查询机器人，结果（包括失败）缓存 1 分钟，供管理后台检查凭据是否有效。
func (s *Service) Bot(ctx context.Context) (*Bot, error) {
	st, err := s.current()
	if err != nil {
		return nil, err
	}
	st.mu.Lock()
	hit := st.probe
	st.mu.Unlock()
	if time.Now().Before(hit.until) {
		return hit.value.bot, hit.value.err
	}
	bot, err := botInfo(ctx, st.client)
	st.mu.Lock()
	st.probe = cached[probe]{probe{bot, err}, time.Now().Add(probeTTL)}
	st.mu.Unlock()
	return bot, err
}

func (s *Service) BotOpenID(ctx context.Context) (string, error) {
	st, err := s.current()
	if err != nil {
		return "", err
	}
	st.mu.Lock()
	id := st.botID
	st.mu.Unlock()
	if id != "" {
		return id, nil
	}
	b, err := botInfo(ctx, st.client)
	if err != nil {
		return "", err
	}
	slog.Info("bot info", "bot", b.Name, "app", st.app.AppID, "openId", b.OpenID)
	st.mu.Lock()
	st.botID = b.OpenID
	st.mu.Unlock()
	return b.OpenID, nil
}

func (s *Service) BotChats(ctx context.Context) []Chat {
	st, err := s.current()
	if err != nil {
		return nil
	}
	st.mu.Lock()
	hit := st.chats
	st.mu.Unlock()
	if time.Now().Before(hit.until) {
		return hit.value
	}
	items, err := ListAll[struct {
		ChatID string `json:"chat_id"`
		Name   string `json:"name"`
	}](ctx, st.client, Call{Method: http.MethodGet, Path: "/open-apis/im/v1/chats", Query: url.Values{"page_size": {"100"}}}, 0)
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
	st.mu.Lock()
	st.chats = cached[[]Chat]{chats, time.Now().Add(memberCacheTTL)}
	st.mu.Unlock()
	return chats
}

func (s *Service) ChatName(ctx context.Context, chatID string) string {
	c, err := s.Client()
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
func (s *Service) ChatMembers(ctx context.Context, chatID string) (members map[string]bool, ok bool) {
	st, err := s.current()
	if err != nil {
		return nil, false
	}
	st.mu.Lock()
	hit := st.members[chatID]
	st.mu.Unlock()
	if time.Now().Before(hit.until) {
		return hit.value, true
	}
	items, err := ListAll[struct {
		MemberID string `json:"member_id"`
	}](ctx, st.client, Call{
		Method: http.MethodGet, Path: "/open-apis/im/v1/chats/" + url.PathEscape(chatID) + "/members",
		Query: url.Values{"member_id_type": {"open_id"}, "page_size": {"100"}},
	}, 0)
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
	st.mu.Lock()
	st.members[chatID] = cached[map[string]bool]{members, time.Now().Add(memberCacheTTL)}
	st.mu.Unlock()
	return members, true
}

// 查询用户展示名称；需要通讯录权限，无权限时返回空字符串。
func (s *Service) UserName(ctx context.Context, openID string) string {
	st, err := s.current()
	if err != nil {
		return ""
	}
	// 若缺少通讯录权限，每次调用都会失败；临时记录拒绝状态，避免每条消息都重复请求和刷警告日志。
	st.mu.Lock()
	denied := time.Now().Before(st.contactDenied)
	st.mu.Unlock()
	if denied {
		return ""
	}
	var out struct {
		Data struct {
			User struct {
				Name string `json:"name"`
			} `json:"user"`
		} `json:"data"`
	}
	err = st.client.Do(ctx, Call{Method: http.MethodGet, Path: "/open-apis/contact/v3/users/" + url.PathEscape(openID), Query: url.Values{"user_id_type": {"open_id"}}}, &out)
	if Code(err) == CodeAppScopeMissing {
		st.mu.Lock()
		st.contactDenied = time.Now().Add(10 * time.Minute)
		st.mu.Unlock()
		slog.Warn("no contact permission; names show as 飞书用户 until the employee authorizes the bot")
	}
	if err != nil {
		return ""
	}
	return out.Data.User.Name
}

// SendAuthCard 私聊给员工发授权卡片。刚发过同样的卡片时不重复发，也返回 nil。
func (s *Service) SendAuthCard(ctx context.Context, openID string, links []AuthLink) error {
	st, err := s.current()
	if err != nil {
		return err
	}
	names := []string{openID}
	for _, l := range links {
		names = append(names, l.Target)
	}
	key := strings.Join(names, " ")
	st.mu.Lock()
	recent := time.Since(st.authCardSent[key]) < authCardCooldown
	st.mu.Unlock()
	if recent {
		return nil
	}
	if _, err := s.Send(ctx, "open_id", openID, "interactive", AuthCard(links), ""); err != nil {
		return err
	}
	st.mu.Lock()
	st.authCardSent[key] = time.Now()
	st.mu.Unlock()
	return nil
}
