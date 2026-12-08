// Package signin is how people get a web session: the first-run setup that creates the first admin, email +
// password, and OIDC identity providers, alongside Feishu OAuth (internal/feishu). It also tells the login page
// which of these are on.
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
	// Feishu reports whether Feishu sign-in is available (an enabled Feishu app).
	Feishu func() bool

	mu        sync.Mutex
	discovery map[string]cachedProvider
}

func New(pool *db.Pool, box *crypto.Box, sessions *auth.Sessions, publicURL string) *Service {
	return &Service{pool: pool, q: query.New(pool), box: box, sessions: sessions, publicURL: publicURL, Feishu: func() bool { return false },
		discovery: map[string]cachedProvider{}}
}

// SetupCode is what the first-run form asks for, so whoever finds the page first on a public address can't make
// themselves admin. It is derived from SECRET_KEY (no storage, the same on every gateway) and only works while
// there is no admin.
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

// Announce logs where to create the first admin, while there is none.
func (s *Service) Announce(ctx context.Context) {
	t, err := s.q.SignInTenant(ctx)
	if err != nil {
		return
	}
	if has, err := s.q.HasAdmin(ctx, t.ID); err != nil || has {
		return
	}
	slog.Warn("no admin yet: open the login page and create the first admin with this setup code", "url", s.publicURL+"/login", "setupCode", s.SetupCode())
}

type Method struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	Name string `json:"name"`
	// URL starts sign-in; the page adds ?next=.
	URL string `json:"url"`
}

type Methods struct {
	Company string `json:"company"`
	// Setup: no admin yet, the page shows only the first-run form.
	Setup bool `json:"setup"`
	// Password is "all" or "admins": who may sign in with a password. Admins always may.
	Password string `json:"password"`
	// Providers are SSO / IM sign-ins in the order the page shows them: OIDC, then Feishu.
	Providers []Method `json:"providers"`
	// AutoRedirect: exactly one provider and the admin turned this on; the page goes straight to it.
	AutoRedirect bool `json:"autoRedirect"`
}

func (s *Service) Methods(ctx context.Context) (*Methods, error) {
	t, err := s.q.SignInTenant(ctx)
	if err != nil {
		return nil, err
	}
	has, err := s.q.HasAdmin(ctx, t.ID)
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
	providers, err := s.q.IdentityProviders(ctx, t.ID)
	if err != nil {
		return nil, err
	}
	for _, p := range providers {
		if p.Enabled {
			m.Providers = append(m.Providers, Method{ID: p.ID, Type: p.Type, Name: p.Name, URL: "/api/auth/oidc/" + p.ID + "/start"})
		}
	}
	if s.Feishu() {
		m.Providers = append(m.Providers, Method{ID: "feishu", Type: "feishu", Name: "使用飞书登录", URL: "/api/auth/feishu"})
	}
	m.AutoRedirect = t.SsoAutoRedirect && len(m.Providers) == 1
	return m, nil
}

// Throttling counts failures in the database, so every gateway sees the same counts.
const throttleWindow = 15 // minutes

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
	// Cheap enough to do on every failure; keeps the table from growing.
	_ = s.q.PruneSignInFailures(ctx)
}

type cachedProvider struct {
	p  *oidcProvider
	at time.Time
}
