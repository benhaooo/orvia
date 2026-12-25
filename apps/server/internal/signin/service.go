// Package signin 负责 Web 端登录入口编排：包括首次初始化创建管理员、邮箱密码登录、OIDC 身份源，
// 以及配合飞书 OAuth（internal/feishu）向登录页暴露当前可用的登录方式。
package signin

import (
	"context"
	"encoding/base32"
	"log/slog"
	"strings"
	"sync"
	"time"

	"orvia/internal/auth"
	"orvia/internal/platform/apperr"
	"orvia/internal/platform/crypto"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
)

type Service struct {
	pool      *db.Pool
	q         *query.Queries
	box       *crypto.Box
	sessions  *auth.Sessions
	publicURL string
	// 返回是否可用飞书登录（即存在已启用的飞书应用）。
	Feishu func() bool
	// 返回管理员是否开着「存到云空间」；飞书可用时才会调用。
	SaveToFeishu func(context.Context) (bool, error)

	mu        sync.Mutex
	discovery map[string]cachedProvider
}

func New(pool *db.Pool, box *crypto.Box, sessions *auth.Sessions, publicURL string) *Service {
	return &Service{
		pool: pool, q: query.New(pool), box: box, sessions: sessions, publicURL: publicURL,
		Feishu:       func() bool { return false },
		SaveToFeishu: func(context.Context) (bool, error) { return false, nil },
		discovery:    map[string]cachedProvider{},
	}
}

// SetupCode 生成首次初始化所需的安装口令，防止服务暴露在公网时被陌生访问者抢注管理员。
// 该口令直接由 SECRET_KEY 派生（无需落库，多网关实例间保持一致），且仅在尚无管理员时有效。
func (s *Service) SetupCode() string {
	raw := base32.StdEncoding.EncodeToString(s.box.Derive("setup-code"))[:12]
	return raw[:4] + "-" + raw[4:8] + "-" + raw[8:]
}

func normalizeCode(c string) string {
	return strings.Map(func(r rune) rune {
		if r == '-' || r == ' ' {
			return -1
		}
		return r
	}, strings.ToUpper(strings.TrimSpace(c)))
}

// Announce 在尚无管理员时于启动日志中输出初始化地址与安装口令。
func (s *Service) Announce(ctx context.Context) {
	if has, err := s.q.HasAdmin(ctx); err != nil || has {
		return
	}
	slog.Warn("no admin yet: open the login page and create the first admin with this setup code", "url", s.publicURL+"/login", "setupCode", s.SetupCode())
}

type Method struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	Name string `json:"name"`
	// 登录发起地址；前端跳转时会按需拼接 ?next= 参数。
	URL string `json:"url"`
}

type Methods struct {
	Company string `json:"company"`
	// 尚无管理员时为 true，登录页仅展示初始化表单。
	Setup bool `json:"setup"`
	// 密码登录开放范围：取值为 "all" 或 "admins"（管理员始终可用）。
	Password string `json:"password"`
	// SSO 与 IM 登录方式列表，按前端展示顺序排列（OIDC 在前，飞书在后）。
	Providers []Method `json:"providers"`
	// 只有一种单点登录方式（OIDC 或飞书）且管理员开启自动跳转时为 true，登录页将直接重定向过去。
	AutoRedirect bool `json:"autoRedirect"`
}

func (s *Service) Methods(ctx context.Context) (*Methods, error) {
	t, err := s.q.Deployment(ctx)
	if err != nil {
		return nil, err
	}
	has, err := s.q.HasAdmin(ctx)
	if err != nil {
		return nil, err
	}
	m := &Methods{Company: t.Name, Setup: !has, Password: "admins", Providers: []Method{}}
	if t.MemberPasswordLogin {
		m.Password = "all"
	}
	if m.Setup {
		return m, nil
	}
	p, err := s.q.OIDCProvider(ctx)
	if err != nil && !db.NoRows(err) {
		return nil, err
	}
	if p.Enabled {
		m.Providers = append(m.Providers, Method{ID: "oidc", Type: "oidc", Name: p.Name, URL: "/api/auth/oidc/start"})
	}
	if s.Feishu() {
		m.Providers = append(m.Providers, Method{ID: "feishu", Type: "feishu", Name: "使用飞书登录", URL: "/api/auth/feishu"})
	}
	m.AutoRedirect = t.SsoAutoRedirect && len(m.Providers) == 1
	return m, nil
}

// 失败次数直接记入数据库，确保多网关实例共享一致的限流计数。
const throttleWindow = 15 // 单位：分钟

type limit struct {
	key string
	max int
}

func (s *Service) throttled(ctx context.Context, limits ...limit) error {
	for _, l := range limits {
		n, err := s.q.CountSignInFailures(ctx, query.CountSignInFailuresParams{Key: l.key, Minutes: throttleWindow})
		if err != nil {
			return err
		}
		if int(n) >= l.max {
			return apperr.TooManyf("尝试次数太多，请 %d 分钟后再试。", throttleWindow)
		}
	}
	return nil
}

func (s *Service) failed(ctx context.Context, limits ...limit) {
	for _, l := range limits {
		if err := s.q.RecordSignInFailure(ctx, l.key); err != nil {
			slog.Warn("record sign-in failure", "err", err)
		}
	}
	// 每次记录失败时顺带清理过期记录，开销极低且能防止表体积无限增长。
	_ = s.q.PruneSignInFailures(ctx)
}

type cachedProvider struct {
	p  *oidcProvider
	at time.Time
}
