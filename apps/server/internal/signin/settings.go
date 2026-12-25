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
	Company        string `json:"company"`
	MemberPassword bool   `json:"memberPassword"`
	AutoRedirect   bool   `json:"autoRedirect"`
	RedirectURL    string `json:"redirectUrl"`
	Feishu         bool   `json:"feishu"`
	// 没有配置身份源时为 null。
	OIDC *ProviderView `json:"oidc"`
}

func (s *Service) Settings(ctx context.Context) (*Settings, error) {
	t, err := s.q.Deployment(ctx)
	if err != nil {
		return nil, err
	}
	out := &Settings{
		Company: t.Name, MemberPassword: t.MemberPasswordLogin, AutoRedirect: t.SsoAutoRedirect, RedirectURL: s.RedirectURL(),
		Feishu: s.Feishu(),
	}
	p, err := s.q.OIDCProvider(ctx)
	if db.NoRows(err) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	out.OIDC = view(p)
	return out, nil
}

func view(p query.OidcProvider) *ProviderView {
	return &ProviderView{
		Name: p.Name, Issuer: p.Issuer, ClientID: p.ClientID, HasSecret: p.ClientSecret != nil,
		Scopes: p.Scopes, Enabled: p.Enabled, AutoCreate: p.AutoCreate, AllowedDomains: p.AllowedDomains,
	}
}

type SettingsInput struct {
	Company        string `json:"company"`
	MemberPassword bool   `json:"memberPassword"`
	AutoRedirect   bool   `json:"autoRedirect"`
}

func (s *Service) SaveSettings(ctx context.Context, in SettingsInput) error {
	company := strings.TrimSpace(in.Company)
	if company == "" || utf8.RuneCountInString(company) > 50 {
		return apperr.Invalidf("请填写企业名称（50 字以内）")
	}
	return db.Tx(ctx, s.pool, func(tx pgx.Tx) error {
		q := query.New(tx)
		if err := q.SetDeploymentName(ctx, company); err != nil {
			return err
		}
		return q.SetSignInSettings(ctx, query.SetSignInSettingsParams{MemberPasswordLogin: in.MemberPassword, SsoAutoRedirect: in.AutoRedirect})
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

// SaveProvider 配置或修改企业的身份源。
func (s *Service) SaveProvider(ctx context.Context, in ProviderInput) (*ProviderView, error) {
	p, err := validateProvider(in)
	if err != nil {
		return nil, err
	}
	secret := s.secret(in.ClientSecret)
	// 密钥只发给它所属的身份源，不能带到新地址。
	cur, err := s.q.OIDCProvider(ctx)
	if err != nil && !db.NoRows(err) {
		return nil, err
	}
	if cur.ClientSecret != nil && cur.Issuer != p.issuer && secret == nil {
		return nil, apperr.Invalidf("改了 Issuer，需要重新填写 Client Secret")
	}
	if in.Enabled {
		if err := s.checkIssuer(ctx, p.issuer); err != nil {
			return nil, err
		}
	}
	row, err := s.q.SaveOIDCProvider(ctx, query.SaveOIDCProviderParams{
		Name: p.name, Issuer: p.issuer, ClientID: p.clientID,
		ClientSecret: secret, Scopes: p.scopes, Enabled: in.Enabled, AutoCreate: in.AutoCreate, AllowedDomains: p.domains,
	})
	if err != nil {
		return nil, err
	}
	return view(row), nil
}

// DeleteProvider 同时删除成员关联的单点登录账号：以后重新配置同一个身份源时，不沿用以前的关联。
func (s *Service) DeleteProvider(ctx context.Context) error {
	return db.Tx(ctx, s.pool, func(tx pgx.Tx) error {
		q := query.New(tx)
		n, err := q.DeleteOIDCProvider(ctx)
		if err != nil {
			return err
		}
		if n == 0 {
			return apperr.ErrNotFound
		}
		return q.DeleteOIDCAccounts(ctx)
	})
}
