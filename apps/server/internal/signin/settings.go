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
	out := &Settings{
		Company: t.Name, MemberPassword: t.MemberPasswordLogin, AutoRedirect: t.SsoAutoRedirect, RedirectURL: s.RedirectURL(),
		Feishu: s.Feishu(), Providers: []ProviderView{},
	}
	for _, p := range rows {
		out.Providers = append(out.Providers, view(p))
	}
	return out, nil
}

func view(p query.IdentityProvider) ProviderView {
	return ProviderView{
		ID: p.ID, Type: p.Type, Name: p.Name, Issuer: p.Issuer, ClientID: p.ClientID, HasSecret: p.ClientSecret != nil,
		Scopes: p.Scopes, Enabled: p.Enabled, AutoCreate: p.AutoCreate, AllowedDomains: p.AllowedDomains,
	}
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
	// 传入 nil 或空字符串时保留已存储的密钥；管理后台永远不会回显密钥原文。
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
	if err != nil || u.Host == "" || (u.Scheme != "https" && (u.Scheme != "http" || !isLocal(u.Hostname()))) {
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

// checkIssuer 在保存已启用的身份源时预先拉取 discovery 配置，使配置拼写错误在后台保存阶段即暴露，而不是拖到登录页才报错。
func (s *Service) checkIssuer(ctx context.Context, issuer string) error {
	if _, err := s.discover(ctx, issuer); err != nil {
		slog.Info("oidc discovery while saving", "issuer", issuer, "err", err)
		// go-oidc 会把完整响应体拼进错误消息（如 "404 Not Found: <html>…"），这里截断只保留状态信息。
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
	row, err := s.q.CreateIdentityProvider(ctx, query.CreateIdentityProviderParams{
		TenantID: tenantID, Name: p.name, Issuer: p.issuer, ClientID: p.clientID,
		ClientSecret: s.secret(in.ClientSecret), Scopes: p.scopes, Enabled: in.Enabled, AutoCreate: in.AutoCreate, AllowedDomains: p.domains,
	})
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
	row, err := s.q.UpdateIdentityProvider(ctx, query.UpdateIdentityProviderParams{
		ID: id, TenantID: tenantID, Name: p.name, Issuer: p.issuer, ClientID: p.clientID,
		ClientSecret: s.secret(in.ClientSecret), Scopes: p.scopes, Enabled: in.Enabled, AutoCreate: in.AutoCreate, AllowedDomains: p.domains,
	})
	if db.NoRows(err) {
		return nil, apperr.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	v := view(row)
	return &v, nil
}

// DeleteProvider 同时清理通过该身份源绑定的外部身份记录，避免后续新建同 subject 身份源时误关联旧用户。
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
