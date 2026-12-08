package signin

import (
	"context"
	"log/slog"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"orvia/internal/platform/apperr"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
)

type ProviderView struct {
	ID             string   `json:"id"`
	Type           string   `json:"type"`
	Name           string   `json:"name"`
	Issuer         string   `json:"issuer"`
	ClientID       string   `json:"clientId"`
	HasSecret      bool     `json:"hasSecret"`
	Scopes         string   `json:"scopes"`
	Enabled        bool     `json:"enabled"`
	AutoCreate     bool     `json:"autoCreate"`
	AllowedDomains []string `json:"allowedDomains"`
}

type Settings struct {
	Company        string         `json:"company"`
	MemberPassword bool           `json:"memberPassword"`
	AutoRedirect   bool           `json:"autoRedirect"`
	RedirectURL    string         `json:"redirectUrl"`
	Feishu         bool           `json:"feishu"`
	Providers      []ProviderView `json:"providers"`
}

func (s *Service) Settings(ctx context.Context, tenantID string) (*Settings, error) {
	t, err := s.q.TenantSettings(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.IdentityProviders(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	out := &Settings{Company: t.Name, MemberPassword: t.MemberPasswordLogin, AutoRedirect: t.SsoAutoRedirect, RedirectURL: s.RedirectURL(),
		Feishu: s.Feishu(), Providers: []ProviderView{}}
	for _, p := range rows {
		out.Providers = append(out.Providers, view(p))
	}
	return out, nil
}

func view(p query.IdentityProvider) ProviderView {
	return ProviderView{ID: p.ID, Type: p.Type, Name: p.Name, Issuer: p.Issuer, ClientID: p.ClientID, HasSecret: p.ClientSecret != nil,
		Scopes: p.Scopes, Enabled: p.Enabled, AutoCreate: p.AutoCreate, AllowedDomains: p.AllowedDomains}
}

type SettingsInput struct {
	Company        string `json:"company"`
	MemberPassword bool   `json:"memberPassword"`
	AutoRedirect   bool   `json:"autoRedirect"`
}

func (s *Service) SaveSettings(ctx context.Context, tenantID string, in SettingsInput) error {
	company := strings.TrimSpace(in.Company)
	if company == "" || utf8.RuneCountInString(company) > 50 {
		return apperr.Invalidf("请填写企业名称（50 字以内）")
	}
	return db.Tx(ctx, s.pool, func(tx pgx.Tx) error {
		q := query.New(tx)
		if err := q.SetTenantName(ctx, query.SetTenantNameParams{ID: tenantID, Name: company}); err != nil {
			return err
		}
		return q.SetSignInSettings(ctx, query.SetSignInSettingsParams{ID: tenantID, MemberPasswordLogin: in.MemberPassword, SsoAutoRedirect: in.AutoRedirect})
	})
}

type ProviderInput struct {
	Name     string `json:"name"`
	Issuer   string `json:"issuer"`
	ClientID string `json:"clientId"`
	// ClientSecret: nil or "" keeps the stored one; the console never gets it back.
	ClientSecret   *string  `json:"clientSecret"`
	Scopes         string   `json:"scopes"`
	Enabled        bool     `json:"enabled"`
	AutoCreate     bool     `json:"autoCreate"`
	AllowedDomains []string `json:"allowedDomains"`
}

type provider struct {
	name, issuer, clientID, scopes string
	domains                        []string
}

func validateProvider(in ProviderInput) (*provider, error) {
	p := &provider{name: strings.TrimSpace(in.Name), issuer: strings.TrimRight(strings.TrimSpace(in.Issuer), "/"), clientID: strings.TrimSpace(in.ClientID)}
	if p.name == "" || utf8.RuneCountInString(p.name) > 20 {
		return nil, apperr.Invalidf("请填写登录按钮的文字（20 字以内）")
	}
	u, err := url.Parse(p.issuer)
	if err != nil || u.Host == "" || (u.Scheme != "https" && !(u.Scheme == "http" && isLocal(u.Hostname()))) {
		return nil, apperr.Invalidf("Issuer 要是 https 地址")
	}
	if p.clientID == "" {
		return nil, apperr.Invalidf("请填写 Client ID")
	}
	scopes := strings.Fields(in.Scopes)
	if len(scopes) == 0 {
		scopes = []string{"openid", "profile", "email"}
	}
	if !slices.Contains(scopes, "openid") {
		scopes = append([]string{"openid"}, scopes...)
	}
	p.scopes = strings.Join(scopes, " ")
	p.domains = []string{}
	for _, d := range in.AllowedDomains {
		d = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(d), "@"))
		if d == "" || slices.Contains(p.domains, d) {
			continue
		}
		if strings.ContainsAny(d, "@/ ") || !strings.Contains(d, ".") {
			return nil, apperr.Invalidf("邮箱域名「%s」格式不对", d)
		}
		p.domains = append(p.domains, d)
	}
	return p, nil
}

func isLocal(host string) bool {
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}

// checkIssuer fetches discovery when saving an enabled provider, so a typo shows up in the console rather than on
// the login page.
func (s *Service) checkIssuer(ctx context.Context, issuer string) error {
	if _, err := s.discover(ctx, issuer); err != nil {
		slog.Info("oidc discovery while saving", "issuer", issuer, "err", err)
		// go-oidc puts the whole response body in the error ("404 Not Found: <html>…"); the status is enough here.
		msg := err.Error()
		if i := strings.Index(msg, ": <"); i > 0 {
			msg = msg[:i]
		}
		if r := []rune(msg); len(r) > 160 {
			msg = string(r[:160]) + "…"
		}
		return apperr.Invalidf("读不到身份源的配置（%s/.well-known/openid-configuration）：%s", issuer, msg)
	}
	return nil
}

func (s *Service) secret(in *string) *string {
	if in == nil || *in == "" {
		return nil
	}
	sealed := s.box.Encrypt(*in)
	return &sealed
}

func (s *Service) CreateProvider(ctx context.Context, tenantID string, in ProviderInput) (*ProviderView, error) {
	p, err := validateProvider(in)
	if err != nil {
		return nil, err
	}
	if in.Enabled {
		if err := s.checkIssuer(ctx, p.issuer); err != nil {
			return nil, err
		}
	}
	row, err := s.q.CreateIdentityProvider(ctx, query.CreateIdentityProviderParams{TenantID: tenantID, Name: p.name, Issuer: p.issuer, ClientID: p.clientID,
		ClientSecret: s.secret(in.ClientSecret), Scopes: p.scopes, Enabled: in.Enabled, AutoCreate: in.AutoCreate, AllowedDomains: p.domains})
	if err != nil {
		return nil, err
	}
	v := view(row)
	return &v, nil
}

func (s *Service) UpdateProvider(ctx context.Context, tenantID, id string, in ProviderInput) (*ProviderView, error) {
	p, err := validateProvider(in)
	if err != nil {
		return nil, err
	}
	if in.Enabled {
		if err := s.checkIssuer(ctx, p.issuer); err != nil {
			return nil, err
		}
	}
	row, err := s.q.UpdateIdentityProvider(ctx, query.UpdateIdentityProviderParams{ID: id, TenantID: tenantID, Name: p.name, Issuer: p.issuer, ClientID: p.clientID,
		ClientSecret: s.secret(in.ClientSecret), Scopes: p.scopes, Enabled: in.Enabled, AutoCreate: in.AutoCreate, AllowedDomains: p.domains})
	if db.NoRows(err) {
		return nil, apperr.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	v := view(row)
	return &v, nil
}

// DeleteProvider also forgets who signed in through it: a provider added later with the same subjects starts fresh.
func (s *Service) DeleteProvider(ctx context.Context, tenantID, id string) error {
	return db.Tx(ctx, s.pool, func(tx pgx.Tx) error {
		q := query.New(tx)
		n, err := q.DeleteIdentityProvider(ctx, query.DeleteIdentityProviderParams{ID: id, TenantID: tenantID})
		if err != nil {
			return err
		}
		if n == 0 {
			return apperr.ErrNotFound
		}
		return q.DeleteProviderIdentities(ctx, id)
	})
}
