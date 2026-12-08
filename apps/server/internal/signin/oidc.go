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
	"golang.org/x/oauth2"

	"orvia/internal/auth"
	"orvia/internal/platform/apperr"
	"orvia/internal/platform/crypto"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
	"orvia/internal/platform/httpx"
)

const (
	flowCookie = "orvia_oidc"
	flowPath   = "/api/auth/oidc"
	flowTTL    = 10 * time.Minute
	// Discovery is cached this long; the key set inside refreshes itself when it meets an unknown key id.
	discoveryTTL = time.Hour
)

func (s *Service) RedirectURL() string { return s.publicURL + "/api/auth/oidc/callback" }

// oidcProvider is an identity provider's discovery document and keys, as go-oidc keeps them.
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

func (s *Service) oauthConfig(p query.IdentityProvider, op *oidcProvider) (*oauth2.Config, error) {
	secret := ""
	if p.ClientSecret != nil {
		var err error
		if secret, err = s.box.Decrypt(*p.ClientSecret); err != nil {
			return nil, err
		}
	}
	return &oauth2.Config{ClientID: p.ClientID, ClientSecret: secret, Endpoint: op.Endpoint(), RedirectURL: s.RedirectURL(),
		Scopes: strings.Fields(p.Scopes)}, nil
}

// flow is what the browser carries from start to callback, encrypted in a cookie scoped to the OIDC paths. It binds
// the callback to the browser that started it (state), and keeps the PKCE verifier and nonce out of the URL.
type flow struct {
	Provider string    `json:"p"`
	State    string    `json:"s"`
	Nonce    string    `json:"n"`
	Verifier string    `json:"v"`
	Next     string    `json:"x"`
	Expires  time.Time `json:"e"`
}

// Start sends the browser to the identity provider.
func (s *Service) Start(w http.ResponseWriter, r *http.Request, providerID, next string) (string, error) {
	if !httpx.IsUUID(providerID) {
		return "", apperr.Invalidf("这个登录方式没有启用。")
	}
	p, err := s.q.IdentityProvider(r.Context(), providerID)
	if db.NoRows(err) || (err == nil && !p.Enabled) {
		return "", apperr.Invalidf("这个登录方式没有启用。")
	}
	if err != nil {
		return "", err
	}
	op, err := s.discover(r.Context(), p.Issuer)
	if err != nil {
		slog.Warn("oidc discovery", "issuer", p.Issuer, "err", err)
		return "", apperr.Invalidf("连不上身份源，请稍后重试或联系管理员。")
	}
	cfg, err := s.oauthConfig(p, op)
	if err != nil {
		return "", err
	}
	f := flow{Provider: p.ID, State: crypto.RandomToken(), Nonce: crypto.RandomToken(), Verifier: oauth2.GenerateVerifier(),
		Next: auth.SafeNext(next), Expires: time.Now().Add(flowTTL)}
	raw, _ := json.Marshal(f)
	http.SetCookie(w, &http.Cookie{Name: flowCookie, Value: s.box.Encrypt(string(raw)), Path: flowPath, MaxAge: int(flowTTL.Seconds()),
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: strings.HasPrefix(s.publicURL, "https://")})
	return cfg.AuthCodeURL(f.State, oidc.Nonce(f.Nonce), oauth2.S256ChallengeOption(f.Verifier)), nil
}

// Claims are what we take from the identity provider.
type Claims struct {
	Subject       string `json:"sub"`
	Email         string `json:"email"`
	EmailVerified bool   `json:"-"`
	Name          string `json:"name"`
	Username      string `json:"preferred_username"`
	Picture       string `json:"picture"`
}

// UnmarshalJSON reads email_verified as either a boolean or "true"/"false": some providers send a string.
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

// Callback finishes sign-in: checks the flow, exchanges the code, verifies the ID token, and finds or creates the
// member. It returns where to go next.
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
	p, err := s.q.IdentityProvider(r.Context(), f.Provider)
	if db.NoRows(err) || (err == nil && !p.Enabled) {
		return nil, "", apperr.Invalidf("这个登录方式没有启用。")
	}
	if err != nil {
		return nil, "", err
	}
	op, err := s.discover(r.Context(), p.Issuer)
	if err != nil {
		slog.Warn("oidc discovery", "issuer", p.Issuer, "err", err)
		return nil, "", apperr.Invalidf("连不上身份源，请稍后重试或联系管理员。")
	}
	cfg, err := s.oauthConfig(p, op)
	if err != nil {
		return nil, "", err
	}
	c, err := Exchange(r.Context(), op, cfg, q.Get("code"), f.Verifier, f.Nonce)
	if err != nil {
		slog.Warn("oidc sign-in", "provider", p.ID, "err", err)
		return nil, "", apperr.Invalidf("身份源没有通过这次登录，请重试。")
	}
	acc, err := s.memberFor(r.Context(), p, c)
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

// Exchange trades the code for tokens and returns the verified ID token's claims, filled in from the userinfo
// endpoint when the ID token leaves out email or name.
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
			// The userinfo answer counts only for the same subject (OIDC Core 5.3.2).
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

// memberFor finds who signed in: by the provider's subject first, then by a verified email matching a member (and
// links them), else creates a member if the provider allows. An unverified email never links an account: anyone
// who can set that address at the provider would get in as that member.
func (s *Service) memberFor(ctx context.Context, p query.IdentityProvider, c *Claims) (*Account, error) {
	disabled := apperr.Invalidf("你的账号已被停用，请联系管理员。")
	for attempt := 0; ; attempt++ {
		found, err := s.q.IdentityByExternal(ctx, query.IdentityByExternalParams{Provider: "oidc", AppID: p.ID, ExternalID: c.Subject})
		if err == nil {
			if found.Status != "active" {
				return nil, disabled
			}
			s.refreshProfile(ctx, found.UserID, c)
			return &Account{UserID: found.UserID, TenantID: p.TenantID}, nil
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
			u, err := s.q.UserByEmail(ctx, query.UserByEmailParams{TenantID: p.TenantID, Email: email})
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
			var emailPtr *string
			if email != "" {
				emailPtr = &email
			}
			userID, err = s.q.CreateAccount(ctx, query.CreateAccountParams{TenantID: p.TenantID, Name: displayName(c), Role: "member", Email: emailPtr})
			if err != nil {
				// Someone else created this email's member at the same moment: look again.
				if db.UniqueViolation(err) && attempt == 0 {
					continue
				}
				return nil, err
			}
		}
		err = s.q.LinkIdentity(ctx, query.LinkIdentityParams{TenantID: p.TenantID, UserID: userID, Provider: "oidc", AppID: p.ID, ExternalID: c.Subject})
		if db.UniqueViolation(err) && attempt == 0 {
			continue // a parallel sign-in of the same person linked first
		}
		if err != nil {
			return nil, err
		}
		s.refreshProfile(ctx, userID, c)
		return &Account{UserID: userID, TenantID: p.TenantID}, nil
	}
}

func mayCreate(p query.IdentityProvider, email string) error {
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
