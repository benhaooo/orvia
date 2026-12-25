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
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"orvia/internal/auth"
	"orvia/internal/platform/crypto"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
)

var ErrNeedsAuthorization = errors.New("not authorized")

const (
	// 提前刷新阈值，防止令牌在接口调用中途过期。
	refreshMargin = 5 * time.Minute
	// 同一用户发送授权卡片的冷却时间，避免短时间内重复发送打扰用户。
	cardCooldown = 10 * time.Minute
)

// 签入 OAuth state 的上下文：空 k 表示员工授权工具（u）；k="login" 表示网页登录；k="link" 表示已登录成员关联飞书账号（u）。
// a 是发起时的应用 ID，换了应用后链接作废。
type authState struct {
	K string `json:"k,omitempty"`
	U string `json:"u,omitempty"`
	A string `json:"a"`
	N string `json:"n,omitempty"`
}

type AuthResult struct {
	Login  bool
	Linked bool
	UserID string

	Name string
	Next string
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

// 管理员工维度的飞书 OAuth 授权：工具以员工本人身份调用飞书，因此只能访问员工原有权限范围内的内容。
// 令牌落库加密并在使用时按需刷新；因 refresh_token 为单次有效，刷新流程需持有数据库行锁防并发竞争。
type UserAuth struct {
	pool      *db.Pool
	q         *query.Queries
	box       *crypto.Box
	feishu    *Service
	publicURL string
	// 开着的飞书工具需要的权限；工具在 internal/tools 里定义，它依赖本包，所以由外面传进来。
	toolScopes func(context.Context) ([]Scope, error)
}

func NewUserAuth(pool *db.Pool, box *crypto.Box, feishu *Service, publicURL string, toolScopes func(context.Context) ([]Scope, error)) *UserAuth {
	return &UserAuth{pool: pool, q: query.New(pool), box: box, feishu: feishu, publicURL: publicURL, toolScopes: toolScopes}
}

// 返回员工用于关联飞书账号的个人页面 URL。
func (a *UserAuth) ProfileURL() string { return a.publicURL + "/me" }

func (a *UserAuth) RedirectURI() string { return a.publicURL + "/api/feishu/oauth/callback" }

func (a *UserAuth) Link(userID string) string {
	return a.publicURL + "/api/feishu/oauth/start?s=" + a.box.Sign(map[string]any{"u": userID, "a": a.feishu.AppID()}, 30*time.Minute)
}

func (a *UserAuth) LoginURL(ctx context.Context, next string) string {
	app, err := a.feishu.Current()
	if err != nil {
		return ""
	}
	return a.AuthorizeURL(ctx, a.box.Sign(map[string]any{"k": "login", "a": app.AppID, "n": next}, 10*time.Minute))
}

// 生成已登录成员关联飞书账号的跳转链接；回调时会校验当前浏览器会话仍属于同一成员。
func (a *UserAuth) LinkURL(ctx context.Context, userID string) string {
	app, err := a.feishu.Current()
	if err != nil {
		return ""
	}
	return a.AuthorizeURL(ctx, a.box.Sign(map[string]any{"k": "link", "u": userID, "a": app.AppID}, 10*time.Minute))
}

// 解析 state 对应的授权用途（"login"、"link"，工具授权为空字符串），验签失败时也返回空字符串。
func (a *UserAuth) Kind(state string) string {
	var s authState
	if !a.box.Verify(state, &s) {
		return ""
	}
	return s.K
}

// 按授权用途组装请求的 scope：登录和关联仅申请基础身份权限，避免因管理员开启了开放平台未开通的工具权限而阻塞登录；
// 工具授权则动态申请当前已启用工具所需的全部 scope，便于管理员新开工具后员工在下次授权时补齐权限。
func (a *UserAuth) AuthorizeURL(ctx context.Context, state string) string {
	var s authState
	if !a.box.Verify(state, &s) {
		return ""
	}
	app, err := a.feishu.App()
	if err != nil || app.AppID != s.A {
		return ""
	}
	scopes := BaseScopes
	if s.K != "login" && s.K != "link" {
		more, err := a.toolScopes(ctx)
		if err != nil {
			slog.Error("scopes of the Feishu tools", "err", err)
			return ""
		}
		scopes = slices.Concat(scopes, more)
	}
	names := make([]string, len(scopes))
	for i, x := range scopes {
		names[i] = x.Scope
	}
	q := url.Values{
		"client_id": {app.AppID}, "response_type": {"code"}, "redirect_uri": {a.RedirectURI()},
		"scope": {strings.Join(names, " ")}, "state": {state},
	}
	return HostsFor(app.Edition).Accounts + "/open-apis/authen/v1/authorize?" + q.Encode()
}

type UserError struct{ Msg string }

func (e *UserError) Error() string { return e.Msg }

var errAppChanged = &UserError{"企业换了新的飞书应用，请重新发起。"}

// 完成上述三种 OAuth 回调流程。signedIn 为当前网页会话成员 ID（未登录为空）：
// 关联流程要求回调者与发起者为同一登录成员，防止关联链接被转发给他人后误将对方飞书账号关联到发起人名下。
func (a *UserAuth) Complete(ctx context.Context, code, state, signedIn string) (*AuthResult, error) {
	var s authState
	if !a.box.Verify(state, &s) {
		return nil, &UserError{"链接已过期，请重新发起。"}
	}
	if s.A != a.feishu.AppID() {
		return nil, errAppChanged
	}
	tok, err := a.tokenRequest(ctx, url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {a.RedirectURI()}})
	if err != nil {
		return nil, err
	}
	info, err := a.userInfo(ctx, tok.AccessToken)
	if err != nil {
		return nil, err
	}

	// 前面两次请求期间应用可能被换掉，所以找成员、关联和存令牌放在同一个事务里，要么都生效，要么都不生效。
	var userID string
	err = inApp(ctx, a.pool, s.A, func(q *query.Queries) error {
		var err error
		userID, err = a.apply(ctx, q, &s, info, tok, signedIn)
		return err
	})
	switch {
	case errors.Is(err, ErrAppChanged):
		return nil, errAppChanged
	case errors.Is(err, ErrDisabled):
		return nil, &UserError{"你的账号已被停用，请联系管理员。"}
	case err != nil:
		if jd, ok := errors.AsType[*JoinDeniedError](err); ok {
			return nil, &UserError{jd.Reason + "已有账号的，用账号登录后，在个人页面关联飞书。"}
		}
		return nil, err
	}
	slog.Info("feishu user authorized", "user", userID, "login", s.K == "login", "scope", tok.Scope)
	return &AuthResult{Login: s.K == "login", Linked: s.K == "link", UserID: userID, Name: info.Name, Next: auth.SafeNext(s.N)}, nil
}

// apply 按授权用途写入结果，返回对应的成员 ID；在 inApp 里执行。
func (a *UserAuth) apply(ctx context.Context, q *query.Queries, s *authState, info *userInfo, tok *tokenResponse, signedIn string) (string, error) {
	account := Account{AppID: s.A, OpenID: info.OpenID, UnionID: info.UnionID}
	userID := s.U
	switch s.K {
	case "login":
		// 管理员只由初始化或现有管理员授予，飞书登录建的都是普通成员。
		var err error
		if userID, err = memberFor(ctx, q, account, info.Name); err != nil {
			return "", err
		}
	case "link":
		if signedIn == "" || signedIn != s.U {
			return "", &UserError{"请先在网页上登录，再从个人页面关联飞书。"}
		}
		if err := link(ctx, q, userID, account); err != nil {
			return "", err
		}
	default:
		// 工具授权链接只给特定员工，若他人点开完成授权则直接拒绝。
		openID, err := q.FeishuOpenID(ctx, userID)
		if db.NoRows(err) || (err == nil && openID != info.OpenID) {
			return "", &UserError{"这个授权链接不是发给你的，请让机器人重新发一个。"}
		}
		if err != nil {
			return "", err
		}
	}

	// 登录与关联申请的 scope 少于工具授权；若该成员此前已有有效令牌则保留不覆盖，否则每次登录都会冲掉工具权限。
	keep := false
	if s.K == "login" || s.K == "link" {
		var err error
		if keep, err = q.HasFeishuToken(ctx, userID); err != nil {
			return "", err
		}
	}
	if !keep {
		c := a.columns(tok)
		if err := q.SaveFeishuToken(ctx, query.SaveFeishuTokenParams{
			UserID: userID, AccessToken: c.access, RefreshToken: c.refresh,
			ExpiresAt: c.expires, RefreshExpiresAt: c.refreshExpires, Scope: c.scope,
		}); err != nil {
			return "", err
		}
	}
	if s.K == "link" {
		// 关联流程保留成员或管理员此前设置好的姓名，仅在头像为空时补全飞书头像。
		if info.AvatarURL == "" {
			return userID, nil
		}
		return userID, q.SetAvatarIfEmpty(ctx, query.SetAvatarIfEmptyParams{ID: userID, AvatarUrl: &info.AvatarURL})
	}
	if info.Name == "" {
		return userID, nil
	}
	return userID, q.SetUserProfile(ctx, query.SetUserProfileParams{ID: userID, Name: info.Name, AvatarUrl: db.NilIfEmpty(info.AvatarURL)})
}

func (a *UserAuth) AccessToken(ctx context.Context, userID string) (string, error) {
	var token string
	err := db.Tx(ctx, a.pool, func(tx pgx.Tx) error {
		q := query.New(tx)
		row, err := q.LockFeishuToken(ctx, userID)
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
		tok, err := a.tokenRequest(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {rt}})
		if err != nil {
			slog.Warn("token refresh failed", "user", userID, "err", err)
			return ErrNeedsAuthorization
		}
		c := a.columns(tok)
		if err := q.UpdateFeishuToken(ctx, query.UpdateFeishuTokenParams{
			UserID: userID, AccessToken: c.access, RefreshToken: c.refresh,
			ExpiresAt: c.expires, RefreshExpiresAt: c.refreshExpires, Scope: c.scope,
		}); err != nil {
			return err
		}
		token = tok.AccessToken
		return nil
	})
	// 令牌不可用且无法刷新时清理过期记录，确保下次调用能重新引导授权。
	if errors.Is(err, ErrNeedsAuthorization) {
		_ = a.Forget(context.WithoutCancel(ctx), userID, true)
	}
	return token, err
}

// 清除被飞书拒绝的令牌以便下次重新授权；onlyExpired 为 true 时保留在此期间已被并发刷新过的新令牌。
func (a *UserAuth) Forget(ctx context.Context, userID string, onlyExpired bool) error {
	if onlyExpired {
		return a.q.DeleteExpiringFeishuToken(ctx, userID)
	}
	return a.q.DeleteFeishuToken(ctx, userID)
}

func (a *UserAuth) SendCard(ctx context.Context, userID, openID string) (bool, error) {
	st, err := a.feishu.current()
	if err != nil {
		return false, err
	}
	st.mu.Lock()
	recent := time.Since(st.cardSentAt[userID]) < cardCooldown
	st.mu.Unlock()
	if recent {
		return false, nil
	}
	if _, err := a.feishu.Send(ctx, "open_id", openID, "interactive", AuthCard(a.Link(userID)), ""); err != nil {
		return false, err
	}
	st.mu.Lock()
	st.cardSentAt[userID] = time.Now()
	st.mu.Unlock()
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

func (a *UserAuth) tokenRequest(ctx context.Context, params url.Values) (*tokenResponse, error) {
	app, err := a.feishu.App()
	if err != nil {
		return nil, err
	}
	params.Set("client_id", app.AppID)
	params.Set("client_secret", app.AppSecret)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, HostsFor(app.Edition).Accounts+"/oauth/v3/token", strings.NewReader(params.Encode()))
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
		code := strconv.Itoa(body.Code)
		if body.Code == 0 {
			code = strconv.Itoa(res.StatusCode)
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

func (a *UserAuth) userInfo(ctx context.Context, accessToken string) (*userInfo, error) {
	app, err := a.feishu.App()
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, HostsFor(app.Edition).Open+"/open-apis/authen/v1/user_info", http.NoBody)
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
