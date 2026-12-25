package signin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/jackc/pgx/v5"
	"golang.org/x/oauth2"

	"orvia/internal/auth"
	"orvia/internal/platform/apperr"
	"orvia/internal/platform/crypto"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
)

const (
	flowCookie = "orvia_oidc"
	flowPath   = "/api/auth/oidc"
	flowTTL    = 10 * time.Minute
	// OIDC discovery 文档缓存时长；遇到未知 key id 时内部的 JWKS 会自动触发刷新。
	discoveryTTL = time.Hour
)

func (s *Service) RedirectURL() string { return s.publicURL + "/api/auth/oidc/callback" }

type oidcProvider = oidc.Provider

func (s *Service) discover(ctx context.Context, issuer string) (*oidcProvider, error) {
	s.mu.Lock()
	c, ok := s.discovery[issuer]
	s.mu.Unlock()
	if ok && time.Since(c.at) < discoveryTTL {
		return c.p, nil
	}
	dctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	p, err := oidc.NewProvider(dctx, issuer)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.discovery[issuer] = cachedProvider{p: p, at: time.Now()}
	s.mu.Unlock()
	return p, nil
}

func (s *Service) oauthConfig(p query.OidcProvider, op *oidcProvider) (*oauth2.Config, error) {
	secret := ""
	if p.ClientSecret != nil {
		var err error
		if secret, err = s.box.Decrypt(*p.ClientSecret); err != nil {
			return nil, err
		}
	}
	return &oauth2.Config{
		ClientID: p.ClientID, ClientSecret: secret, Endpoint: op.Endpoint(), RedirectURL: s.RedirectURL(),
		Scopes: strings.Fields(p.Scopes),
	}, nil
}

// flow 保存从 OIDC 发起到回调期间的浏览器状态，加密存放在限定于 OIDC 路径的 Cookie 中：
// 通过 state 将回调绑定到发起登录的同一浏览器，同时避免将 PKCE verifier 和 nonce 暴露在 URL 里。
type flow struct {
	State    string    `json:"s"`
	Nonce    string    `json:"n"`
	Verifier string    `json:"v"`
	Next     string    `json:"x"`
	Expires  time.Time `json:"e"`
}

// provider 返回已启用的身份源，以及从它的 issuer 读到的端点和客户端配置。
func (s *Service) provider(ctx context.Context) (*query.OidcProvider, *oidcProvider, *oauth2.Config, error) {
	p, err := s.q.OIDCProvider(ctx)
	if db.NoRows(err) || (err == nil && !p.Enabled) {
		return nil, nil, nil, apperr.Invalidf("这个登录方式没有启用。")
	}
	if err != nil {
		return nil, nil, nil, err
	}
	op, err := s.discover(ctx, p.Issuer)
	if err != nil {
		slog.Warn("oidc discovery", "issuer", p.Issuer, "err", err)
		return nil, nil, nil, apperr.Invalidf("连不上身份源，请稍后重试或联系管理员。")
	}
	cfg, err := s.oauthConfig(p, op)
	return &p, op, cfg, err
}

func (s *Service) Start(w http.ResponseWriter, r *http.Request, next string) (string, error) {
	_, _, cfg, err := s.provider(r.Context())
	if err != nil {
		return "", err
	}
	f := flow{
		State: crypto.RandomToken(), Nonce: crypto.RandomToken(), Verifier: oauth2.GenerateVerifier(),
		Next: auth.SafeNext(next), Expires: time.Now().Add(flowTTL),
	}
	raw, _ := json.Marshal(f)
	http.SetCookie(w, &http.Cookie{
		Name: flowCookie, Value: s.box.Encrypt(string(raw)), Path: flowPath, MaxAge: int(flowTTL.Seconds()),
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: strings.HasPrefix(s.publicURL, "https://"),
	})
	return cfg.AuthCodeURL(f.State, oidc.Nonce(f.Nonce), oauth2.S256ChallengeOption(f.Verifier)), nil
}

type Claims struct {
	Subject       string `json:"sub"`
	Email         string `json:"email"`
	EmailVerified bool   `json:"-"`
	Name          string `json:"name"`
	Username      string `json:"preferred_username"`
	Picture       string `json:"picture"`
}

// UnmarshalJSON 兼容布尔值与 "true"/"false" 字符串形式的 email_verified（部分身份源会返回字符串）。
func (c *Claims) UnmarshalJSON(b []byte) error {
	type plain Claims
	var raw struct {
		plain
		Verified any `json:"email_verified"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	*c = Claims(raw.plain)
	switch v := raw.Verified.(type) {
	case bool:
		c.EmailVerified = v
	case string:
		c.EmailVerified = strings.EqualFold(v, "true")
	}
	return nil
}

// Callback 完成 OIDC 回调流程：校验 flow 状态、换取 token、验证 id_token、匹配或创建成员，并返回登录后的跳转路径。
func (s *Service) Callback(w http.ResponseWriter, r *http.Request) (*Account, string, error) {
	f, err := s.readFlow(r)
	http.SetCookie(w, &http.Cookie{Name: flowCookie, Value: "", Path: flowPath, MaxAge: -1})
	if err != nil {
		return nil, "", err
	}
	q := r.URL.Query()
	if q.Get("state") != f.State {
		return nil, "", apperr.Invalidf("登录已过期，请重新登录。")
	}
	if e := q.Get("error"); e != "" {
		msg := q.Get("error_description")
		if msg == "" {
			msg = e
		}
		return nil, "", apperr.Invalidf("身份源没有通过这次登录：%s", msg)
	}
	p, op, cfg, err := s.provider(r.Context())
	if err != nil {
		return nil, "", err
	}
	c, err := Exchange(r.Context(), op, cfg, q.Get("code"), f.Verifier, f.Nonce)
	if err != nil {
		slog.Warn("oidc sign-in", "issuer", p.Issuer, "err", err)
		return nil, "", apperr.Invalidf("身份源没有通过这次登录，请重试。")
	}
	acc, err := s.memberFor(r.Context(), *p, c)
	if err != nil {
		return nil, "", err
	}
	return acc, f.Next, nil
}

func (s *Service) readFlow(r *http.Request) (*flow, error) {
	expired := apperr.Invalidf("登录已过期，请重新登录。")
	ck, err := r.Cookie(flowCookie)
	if err != nil {
		return nil, expired
	}
	plain, err := s.box.Decrypt(ck.Value)
	if err != nil {
		return nil, expired
	}
	var f flow
	if json.Unmarshal([]byte(plain), &f) != nil || time.Now().After(f.Expires) {
		return nil, expired
	}
	return &f, nil
}

// Exchange 用授权码换取 token 并校验 id_token，若 id_token 中缺少 email 或 name，则进一步从 userinfo 端点补全 claims。
func Exchange(ctx context.Context, op *oidcProvider, cfg *oauth2.Config, code, verifier, nonce string) (*Claims, error) {
	if code == "" {
		return nil, errors.New("no code")
	}
	tok, err := cfg.Exchange(ctx, code, oauth2.VerifierOption(verifier))
	if err != nil {
		return nil, fmt.Errorf("exchange: %w", err)
	}
	raw, ok := tok.Extra("id_token").(string)
	if !ok || raw == "" {
		return nil, errors.New("no id_token in the token response")
	}
	idt, err := op.Verifier(&oidc.Config{ClientID: cfg.ClientID}).Verify(ctx, raw)
	if err != nil {
		return nil, fmt.Errorf("verify id_token: %w", err)
	}
	if idt.Nonce != nonce {
		return nil, errors.New("id_token nonce mismatch")
	}
	var c Claims
	if err := idt.Claims(&c); err != nil {
		return nil, err
	}
	if c.Subject == "" {
		return nil, errors.New("id_token has no sub")
	}
	if c.Email == "" || c.Name == "" {
		if info, err := op.UserInfo(ctx, oauth2.StaticTokenSource(tok)); err == nil {
			var more Claims
			// 仅当 userinfo 返回的 sub 与 id_token 一致时才采信其字段（OIDC Core 5.3.2 规范要求）。
			if info.Claims(&more) == nil && more.Subject == c.Subject {
				if c.Email == "" {
					c.Email, c.EmailVerified = more.Email, more.EmailVerified
				}
				if c.Name == "" {
					c.Name = more.Name
				}
				if c.Username == "" {
					c.Username = more.Username
				}
				if c.Picture == "" {
					c.Picture = more.Picture
				}
			}
		}
	}
	return &c, nil
}

// memberFor 按以下优先级定位登录成员：先按 issuer 和 subject 匹配已关联的账号，其次按已验证邮箱匹配并自动关联，最后在允许自动建号时创建新成员。
// 绝不基于未验证邮箱关联已有账号，防止用户在身份源侧任意修改邮箱后接管他人账号。
func (s *Service) memberFor(ctx context.Context, p query.OidcProvider, c *Claims) (*Account, error) {
	disabled := apperr.Invalidf("你的账号已被停用，请联系管理员。")
	for attempt := 0; ; attempt++ {
		found, err := s.q.OIDCMember(ctx, query.OIDCMemberParams{Issuer: p.Issuer, Subject: c.Subject})
		if err == nil {
			if found.Status != "active" {
				return nil, disabled
			}
			s.refreshProfile(ctx, found.UserID, c)
			return &Account{UserID: found.UserID}, nil
		}
		if !db.NoRows(err) {
			return nil, err
		}

		email := ""
		if c.EmailVerified {
			email, _ = NormalizeEmail(c.Email)
		}
		userID := ""
		if email != "" {
			u, err := s.q.UserByEmail(ctx, email)
			switch {
			case err == nil && u.Status != "active":
				return nil, disabled
			case err == nil:
				userID = u.ID
			case !db.NoRows(err):
				return nil, err
			}
		}
		if userID == "" {
			if err := mayCreate(p, email); err != nil {
				return nil, err
			}
		}
		err = db.Tx(ctx, s.pool, func(tx pgx.Tx) error {
			q := query.New(tx)
			if userID == "" {
				var err error
				if userID, err = q.CreateAccount(ctx, query.CreateAccountParams{Name: displayName(c), Role: "member", Email: db.NilIfEmpty(email)}); err != nil {
					return err
				}
			}
			return q.SaveOIDCAccount(ctx, query.SaveOIDCAccountParams{UserID: userID, Issuer: p.Issuer, Subject: c.Subject})
		})
		// 同一个人的另一次登录刚好先建好或关联了成员，重查一次就能找到。
		if db.UniqueViolation(err) && attempt == 0 {
			continue
		}
		if err != nil {
			return nil, err
		}
		s.refreshProfile(ctx, userID, c)
		return &Account{UserID: userID}, nil
	}
}

func mayCreate(p query.OidcProvider, email string) error {
	if !p.AutoCreate {
		return apperr.Invalidf("你还不是这个企业的成员，请联系管理员开通。")
	}
	if len(p.AllowedDomains) == 0 {
		return nil
	}
	_, domain, _ := strings.Cut(email, "@")
	for _, d := range p.AllowedDomains {
		if domain != "" && domain == d {
			return nil
		}
	}
	return apperr.Invalidf("只有指定邮箱域名的账号可以加入，请联系管理员。")
}

func displayName(c *Claims) string {
	for _, n := range []string{c.Name, c.Username} {
		if n = strings.TrimSpace(n); n != "" {
			return n
		}
	}
	if local, _, ok := strings.Cut(c.Email, "@"); ok && local != "" {
		return local
	}
	return "新成员"
}

func (s *Service) refreshProfile(ctx context.Context, userID string, c *Claims) {
	name := strings.TrimSpace(c.Name)
	if name == "" {
		return
	}
	var avatar *string
	if u, err := url.Parse(c.Picture); err == nil && (u.Scheme == "https" || u.Scheme == "http") {
		avatar = &c.Picture
	}
	if err := s.q.RefreshProfile(ctx, query.RefreshProfileParams{ID: userID, Name: name, AvatarUrl: avatar}); err != nil {
		slog.Warn("update profile from oidc", "user", userID, "err", err)
	}
}
