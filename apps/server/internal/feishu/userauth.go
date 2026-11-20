package feishu

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"orvia/internal/platform/crypto"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
)

// ErrNeedsAuthorization: the employee hasn't authorized us (or the grant expired / lacks a scope).
var ErrNeedsAuthorization = errors.New("not authorized")

// UnknownName is used until we can read someone's real name (contact permission, or the employee authorizing us).
const UnknownName = "飞书用户"

const (
	// refreshMargin: refresh this long before expiry so a token never dies mid-call.
	refreshMargin = 5 * time.Minute
	// cardCooldown: don't send the same person another authorization card sooner than this.
	cardCooldown = 10 * time.Minute
)

// authState is signed into the OAuth state: "this employee grants tools access" (u) or "someone signs in" (k: login).
type authState struct {
	K string `json:"k,omitempty"`
	U string `json:"u,omitempty"`
	A string `json:"a"`
	// N is where to go after web sign-in.
	N string `json:"n,omitempty"`
}

// AuthResult is what the OAuth callback produced.
type AuthResult struct {
	Login    bool
	UserID   string
	TenantID string
	Name     string
	Next     string
}

type tokenResponse struct {
	Code                  int    `json:"code"`
	Error                 string `json:"error"`
	ErrorDescription      string `json:"error_description"`
	AccessToken           string `json:"access_token"`
	ExpiresIn             int    `json:"expires_in"`
	RefreshToken          string `json:"refresh_token"`
	RefreshTokenExpiresIn int    `json:"refresh_token_expires_in"`
	Scope                 string `json:"scope"`
}

// UserAuth is employee authorization (OAuth): tools call Feishu as the employee, so they only ever see what the
// employee can see. Tokens are encrypted at rest and refreshed on use; refresh tokens are single-use, so refreshing
// holds a row lock.
type UserAuth struct {
	pool      *db.Pool
	q         *query.Queries
	box       *crypto.Box
	feishu    *Service
	publicURL string

	mu         sync.Mutex
	cardSentAt map[string]time.Time
}

func NewUserAuth(pool *db.Pool, box *crypto.Box, feishu *Service, publicURL string) *UserAuth {
	return &UserAuth{pool: pool, q: query.New(pool), box: box, feishu: feishu, publicURL: publicURL, cardSentAt: map[string]time.Time{}}
}

func (a *UserAuth) RedirectURI() string { return a.publicURL + "/api/feishu/oauth/callback" }

// Link is a short link (ours) that starts authorization for this user; valid 30 minutes.
func (a *UserAuth) Link(userID, appID string) string {
	return a.publicURL + "/api/feishu/oauth/start?s=" + a.box.Sign(map[string]any{"u": userID, "a": appID}, 30*time.Minute)
}

// LoginURL is the authorize URL for signing in to the web with Feishu (the same grant lets tools act as the employee).
func (a *UserAuth) LoginURL(next string) string {
	app := a.feishu.FirstApp()
	if app == nil {
		return ""
	}
	return a.AuthorizeURL(a.box.Sign(map[string]any{"k": "login", "a": app.AppID, "n": next}, 10*time.Minute))
}

// AuthorizeURL is the Feishu authorize URL for a signed state, or "" if the state is invalid or expired.
func (a *UserAuth) AuthorizeURL(state string) string {
	var s authState
	if !a.box.Verify(state, &s) {
		return ""
	}
	app, err := a.feishu.App(s.A)
	if err != nil {
		return ""
	}
	q := url.Values{"client_id": {s.A}, "response_type": {"code"}, "redirect_uri": {a.RedirectURI()}, "scope": {app.UserScopes}, "state": {state}}
	return a.feishu.Hosts(s.A).Accounts + "/open-apis/authen/v1/authorize?" + q.Encode()
}

// UserError is a failure whose message is meant for the person in the browser.
type UserError struct{ Msg string }

func (e *UserError) Error() string { return e.Msg }

// Complete is the OAuth callback: exchange the code, find (or, for sign-in, create) our user, store the tokens.
func (a *UserAuth) Complete(ctx context.Context, code, state string) (*AuthResult, error) {
	var s authState
	if !a.box.Verify(state, &s) {
		return nil, &UserError{"链接已过期，请重新发起。"}
	}
	tok, err := a.tokenRequest(ctx, s.A, url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {a.RedirectURI()}})
	if err != nil {
		return nil, err
	}
	info, err := a.userInfo(ctx, s.A, tok.AccessToken)
	if err != nil {
		return nil, err
	}

	var userID, tenantID string
	if s.K == "login" {
		if userID, tenantID, err = a.userForOpenID(ctx, s.A, info.OpenID, info.UnionID, info.Name); err != nil {
			return nil, err
		}
	} else {
		// The link was made for one employee; refuse if someone else opened it.
		ident, err := a.q.IdentityOfUser(ctx, query.IdentityOfUserParams{UserID: s.U, AppID: s.A})
		if db.NoRows(err) || (err == nil && ident.ExternalID != info.OpenID) {
			return nil, &UserError{"这个授权链接不是发给你的，请让机器人重新发一个。"}
		}
		if err != nil {
			return nil, err
		}
		userID, tenantID = s.U, ident.TenantID
	}

	if err := a.save(ctx, tenantID, userID, s.A, tok); err != nil {
		return nil, err
	}
	if info.Name != "" {
		if err := a.q.SetUserProfile(ctx, query.SetUserProfileParams{ID: userID, Name: info.Name, AvatarUrl: nullable(info.AvatarURL)}); err != nil {
			return nil, err
		}
	}
	slog.Info("feishu user authorized", "user", userID, "login", s.K == "login", "scope", tok.Scope)
	return &AuthResult{Login: s.K == "login", UserID: userID, TenantID: tenantID, Name: info.Name, Next: safeNext(s.N)}, nil
}

// safeNext allows only same-site paths after sign-in, never another host.
func safeNext(n string) string {
	if strings.HasPrefix(n, "/") && !strings.HasPrefix(n, "//") {
		return n
	}
	return "/"
}

// userForOpenID is our user for a Feishu account, created on first sign-in. The first person to sign in to a tenant
// becomes its admin.
func (a *UserAuth) userForOpenID(ctx context.Context, appID, openID, unionID, name string) (userID, tenantID string, err error) {
	found, err := a.q.IdentityByOpenID(ctx, query.IdentityByOpenIDParams{AppID: appID, ExternalID: openID})
	switch {
	case err == nil && found.Status != "active":
		return "", "", &UserError{"你的账号已被停用，请联系管理员。"}
	case err == nil:
		userID, tenantID = found.UserID, found.TenantID
	case db.NoRows(err):
		if tenantID, err = a.q.TenantForApp(ctx, appID); err != nil || tenantID == "" {
			return "", "", &UserError{"系统还没有初始化。"}
		}
		if name == "" {
			name = UnknownName
		}
		if userID, err = CreateLinkedUser(ctx, a.pool, tenantID, appID, openID, unionID, name); err != nil {
			return "", "", err
		}
	default:
		return "", "", err
	}
	n, err := a.q.PromoteFirstAdmin(ctx, query.PromoteFirstAdminParams{UserID: userID, TenantID: tenantID})
	if err != nil {
		return "", "", err
	}
	if n > 0 {
		slog.Info("first user to sign in becomes admin", "user", userID)
	}
	return userID, tenantID, nil
}

// CreateLinkedUser creates a member and links their Feishu account, in one transaction.
func CreateLinkedUser(ctx context.Context, pool *db.Pool, tenantID, appID, openID, unionID, name string) (string, error) {
	var userID string
	err := db.Tx(ctx, pool, func(tx pgx.Tx) error {
		q := query.New(tx)
		var err error
		if userID, err = q.CreateUser(ctx, query.CreateUserParams{TenantID: tenantID, Name: name, Role: "member"}); err != nil {
			return err
		}
		return q.CreateIdentity(ctx, query.CreateIdentityParams{TenantID: tenantID, UserID: userID, AppID: appID, ExternalID: openID, UnionID: nullable(unionID)})
	})
	return userID, err
}

// AccessToken is a valid access token for the employee, refreshed if needed. ErrNeedsAuthorization if there is none.
func (a *UserAuth) AccessToken(ctx context.Context, userID, appID string) (string, error) {
	var token string
	err := db.Tx(ctx, a.pool, func(tx pgx.Tx) error {
		q := query.New(tx)
		row, err := q.LockUserToken(ctx, query.LockUserTokenParams{UserID: userID, AppID: appID})
		if db.NoRows(err) {
			return ErrNeedsAuthorization
		}
		if err != nil {
			return err
		}
		if time.Until(row.ExpiresAt) > refreshMargin {
			token, err = a.box.Decrypt(row.AccessToken)
			return err
		}
		if row.RefreshToken == nil || (row.RefreshExpiresAt != nil && row.RefreshExpiresAt.Before(time.Now())) {
			return ErrNeedsAuthorization
		}
		rt, err := a.box.Decrypt(*row.RefreshToken)
		if err != nil {
			return ErrNeedsAuthorization
		}
		tok, err := a.tokenRequest(ctx, appID, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {rt}})
		if err != nil {
			slog.Warn("token refresh failed", "user", userID, "err", err)
			return ErrNeedsAuthorization
		}
		c := a.columns(tok)
		if err := q.UpdateUserToken(ctx, query.UpdateUserTokenParams{ID: row.ID, AccessToken: c.access, RefreshToken: c.refresh,
			ExpiresAt: c.expires, RefreshExpiresAt: c.refreshExpires, Scope: c.scope}); err != nil {
			return err
		}
		token = tok.AccessToken
		return nil
	})
	// A token that can't be used or refreshed is dropped, so the next call asks for authorization again.
	if errors.Is(err, ErrNeedsAuthorization) {
		_ = a.Forget(context.WithoutCancel(ctx), userID, appID, true)
	}
	return token, err
}

// Forget drops a token Feishu rejected, so the next call asks for authorization again. onlyExpired keeps a token
// that was refreshed meanwhile.
func (a *UserAuth) Forget(ctx context.Context, userID, appID string, onlyExpired bool) error {
	if onlyExpired {
		return a.q.DeleteExpiringUserToken(ctx, query.DeleteExpiringUserTokenParams{UserID: userID, AppID: appID})
	}
	return a.q.DeleteUserToken(ctx, query.DeleteUserTokenParams{UserID: userID, AppID: appID})
}

// SendCard DMs the employee an authorization card, at most once per cooldown. False if one was sent recently.
func (a *UserAuth) SendCard(ctx context.Context, userID, appID, openID string) (bool, error) {
	key := appID + ":" + userID
	a.mu.Lock()
	recent := time.Since(a.cardSentAt[key]) < cardCooldown
	a.mu.Unlock()
	if recent {
		return false, nil
	}
	if _, err := a.feishu.Send(ctx, appID, "open_id", openID, "interactive", AuthCard(a.Link(userID, appID))); err != nil {
		return false, err
	}
	a.mu.Lock()
	a.cardSentAt[key] = time.Now()
	a.mu.Unlock()
	return true, nil
}

type tokenColumns struct {
	access         string
	refresh        *string
	expires        time.Time
	refreshExpires *time.Time
	scope          string
}

func (a *UserAuth) columns(tok *tokenResponse) tokenColumns {
	now := time.Now()
	expiresIn := tok.ExpiresIn
	if expiresIn == 0 {
		expiresIn = 7200
	}
	c := tokenColumns{access: a.box.Encrypt(tok.AccessToken), expires: now.Add(time.Duration(expiresIn) * time.Second), scope: tok.Scope}
	if tok.RefreshToken != "" {
		r := a.box.Encrypt(tok.RefreshToken)
		c.refresh = &r
	}
	if tok.RefreshTokenExpiresIn > 0 {
		t := now.Add(time.Duration(tok.RefreshTokenExpiresIn) * time.Second)
		c.refreshExpires = &t
	}
	return c
}

func (a *UserAuth) save(ctx context.Context, tenantID, userID, appID string, tok *tokenResponse) error {
	c := a.columns(tok)
	return a.q.UpsertUserToken(ctx, query.UpsertUserTokenParams{TenantID: tenantID, UserID: userID, AppID: appID, AccessToken: c.access,
		RefreshToken: c.refresh, ExpiresAt: c.expires, RefreshExpiresAt: c.refreshExpires, Scope: c.scope})
}

func (a *UserAuth) tokenRequest(ctx context.Context, appID string, params url.Values) (*tokenResponse, error) {
	app, err := a.feishu.App(appID)
	if err != nil {
		return nil, err
	}
	params.Set("client_id", app.AppID)
	params.Set("client_secret", app.AppSecret)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.feishu.Hosts(appID).Accounts+"/oauth/v3/token", strings.NewReader(params.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("content-type", "application/x-www-form-urlencoded")
	res, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	var body tokenResponse
	_ = json.Unmarshal(raw, &body)
	if res.StatusCode >= 300 || body.Code != 0 || body.AccessToken == "" {
		code := fmt.Sprint(body.Code)
		if body.Code == 0 {
			code = fmt.Sprint(res.StatusCode)
		}
		desc := body.ErrorDescription
		if desc == "" {
			desc = body.Error
		}
		return nil, fmt.Errorf("token: %s %s", code, desc)
	}
	return &body, nil
}

type userInfo struct {
	OpenID    string `json:"open_id"`
	UnionID   string `json:"union_id"`
	Name      string `json:"name"`
	AvatarURL string `json:"avatar_url"`
}

func (a *UserAuth) userInfo(ctx context.Context, appID, accessToken string) (*userInfo, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.feishu.Hosts(appID).Open+"/open-apis/authen/v1/user_info", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("authorization", "Bearer "+accessToken)
	res, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	var body struct {
		Code int       `json:"code"`
		Msg  string    `json:"msg"`
		Data *userInfo `json:"data"`
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		return nil, err
	}
	if body.Code != 0 || body.Data == nil {
		return nil, fmt.Errorf("user_info: %d %s", body.Code, body.Msg)
	}
	return body.Data, nil
}

func nullable(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
