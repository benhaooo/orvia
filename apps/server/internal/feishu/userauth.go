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

	"orvia/internal/auth"
	"orvia/internal/platform/crypto"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
	"orvia/internal/signin"
)

var ErrNeedsAuthorization = errors.New("not authorized")

const UnknownName = "飞书用户"

const (
	// refreshMargin: refresh this long before expiry so a token never dies mid-call.
	refreshMargin = 5 * time.Minute
	// cardCooldown: don't send the same person another authorization card sooner than this.
	cardCooldown = 10 * time.Minute
)

// authState is signed into the OAuth state: "this employee grants tools access" (u), "someone signs in"
// (k: login), or "this signed-in member links their Feishu account" (k: link, u).
type authState struct {
	K string `json:"k,omitempty"`
	U string `json:"u,omitempty"`
	A string `json:"a"`
	N string `json:"n,omitempty"`
}

type AuthResult struct {
	Login    bool
	Linked   bool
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

// ProfileURL is the web page where people link their Feishu account.
func (a *UserAuth) ProfileURL() string { return a.publicURL + "/me" }

func (a *UserAuth) RedirectURI() string { return a.publicURL + "/api/feishu/oauth/callback" }

func (a *UserAuth) Link(userID, appID string) string {
	return a.publicURL + "/api/feishu/oauth/start?s=" + a.box.Sign(map[string]any{"u": userID, "a": appID}, 30*time.Minute)
}

func (a *UserAuth) LoginURL(ctx context.Context, next string) string {
	app := a.feishu.FirstApp()
	if app == nil {
		return ""
	}
	return a.AuthorizeURL(ctx, a.box.Sign(map[string]any{"k": "login", "a": app.AppID, "n": next}, 10*time.Minute))
}

// LinkURL links the signed-in member's Feishu account; the callback checks it is still them.
func (a *UserAuth) LinkURL(ctx context.Context, userID string) string {
	app := a.feishu.FirstApp()
	if app == nil {
		return ""
	}
	return a.AuthorizeURL(ctx, a.box.Sign(map[string]any{"k": "link", "u": userID, "a": app.AppID}, 10*time.Minute))
}

// Kind is what a state was made for ("login", "link", or "" for a tools authorization), "" when it doesn't verify.
func (a *UserAuth) Kind(state string) string {
	var s authState
	if !a.box.Verify(state, &s) {
		return ""
	}
	return s.K
}

// AuthorizeURL asks for scopes by what the state is for. Signing in and linking ask only for who the person is:
// Feishu refuses the whole authorization when any requested scope isn't opened on the open platform, and signing in
// must keep working whatever tools an admin turns on. Authorizing tools (the card, a missing scope) asks for what
// the tenant's Feishu tools need now, so turning a tool on makes the next authorization include it.
func (a *UserAuth) AuthorizeURL(ctx context.Context, state string) string {
	var s authState
	if !a.box.Verify(state, &s) {
		return ""
	}
	app, err := a.feishu.App(s.A)
	if err != nil {
		return ""
	}
	scopes := strings.Join(BaseScopes, " ")
	if s.K != "login" && s.K != "link" {
		scopes = strings.Join(a.feishu.userScopes(ctx, app.TenantID), " ")
	}
	q := url.Values{"client_id": {s.A}, "response_type": {"code"}, "redirect_uri": {a.RedirectURI()}, "scope": {scopes}, "state": {state}}
	return a.feishu.Hosts(s.A).Accounts + "/open-apis/authen/v1/authorize?" + q.Encode()
}

type UserError struct{ Msg string }

func (e *UserError) Error() string { return e.Msg }

// Complete finishes any of the three flows. signedIn is the web session's member ("" if none): linking only goes
// through for the member who started it, or a link sent to someone else would attach their Feishu account to the
// sender.
func (a *UserAuth) Complete(ctx context.Context, code, state, signedIn string) (*AuthResult, error) {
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
	switch s.K {
	case "login":
		if userID, tenantID, err = a.userForOpenID(ctx, s.A, info.OpenID, info.UnionID, info.Name); err != nil {
			return nil, err
		}
	case "link":
		if signedIn == "" || signedIn != s.U {
			return nil, &UserError{"请先在网页上登录，再从个人页面关联飞书。"}
		}
		if tenantID, err = a.link(ctx, s.U, s.A, info.OpenID, info.UnionID); err != nil {
			return nil, err
		}
		userID = s.U
	default:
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

	// Signing in and linking ask for fewer scopes than authorizing tools: keep a token the person already has, or
	// every sign-in would take away what they granted the tools.
	keep := false
	if s.K == "login" || s.K == "link" {
		if keep, err = a.q.HasUserToken(ctx, query.HasUserTokenParams{UserID: userID, AppID: s.A}); err != nil {
			return nil, err
		}
	}
	if !keep {
		if err := a.save(ctx, tenantID, userID, s.A, tok); err != nil {
			return nil, err
		}
	}
	if s.K == "link" {
		// The member already has the name they or an admin chose; only fill in a missing avatar.
		if info.AvatarURL != "" {
			if err := a.q.SetAvatarIfEmpty(ctx, query.SetAvatarIfEmptyParams{ID: userID, AvatarUrl: &info.AvatarURL}); err != nil {
				return nil, err
			}
		}
	} else if info.Name != "" {
		if err := a.q.SetUserProfile(ctx, query.SetUserProfileParams{ID: userID, Name: info.Name, AvatarUrl: nullable(info.AvatarURL)}); err != nil {
			return nil, err
		}
	}
	slog.Info("feishu user authorized", "user", userID, "login", s.K == "login", "scope", tok.Scope)
	return &AuthResult{Login: s.K == "login", Linked: s.K == "link", UserID: userID, TenantID: tenantID, Name: info.Name, Next: auth.SafeNext(s.N)}, nil
}

// userForOpenID is our user for a Feishu account, created as a member on first sign-in. Admins come from the
// first-run setup, never from signing in first.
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
	return userID, tenantID, nil
}

// link attaches a Feishu account to a member. If the bot had already made a member for that account (they messaged
// it before linking), that member is merged into this one; a Feishu account that belongs to a real member is refused.
func (a *UserAuth) link(ctx context.Context, userID, appID, openID, unionID string) (string, error) {
	var tenantID string
	err := db.Tx(ctx, a.pool, func(tx pgx.Tx) error {
		q := query.New(tx)
		var err error
		if tenantID, err = q.UserTenant(ctx, userID); err != nil {
			return err
		}
		mine, err := q.IdentityOfUser(ctx, query.IdentityOfUserParams{UserID: userID, AppID: appID})
		if err == nil {
			if mine.ExternalID == openID {
				return nil
			}
			return &UserError{"你已经关联了另一个飞书账号，请先在个人页面解除关联。"}
		}
		if !db.NoRows(err) {
			return err
		}
		found, err := q.IdentityByOpenID(ctx, query.IdentityByOpenIDParams{AppID: appID, ExternalID: openID})
		if db.NoRows(err) {
			return q.CreateIdentity(ctx, query.CreateIdentityParams{TenantID: tenantID, UserID: userID, AppID: appID, ExternalID: openID, UnionID: nullable(unionID)})
		}
		if err != nil {
			return err
		}
		botMade, err := q.IsBotMadeMember(ctx, found.UserID)
		if err != nil {
			return err
		}
		if !botMade {
			return &UserError{fmt.Sprintf("这个飞书账号已经属于成员「%s」，请联系管理员。", found.Name)}
		}
		slog.Info("merging the bot-made member into the one linking", "from", found.UserID, "to", userID)
		return signin.MergeMember(ctx, q, found.UserID, userID)
	})
	return tenantID, err
}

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
