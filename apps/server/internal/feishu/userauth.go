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
	"strconv"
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
	// 提前刷新阈值，防止令牌在接口调用中途过期。
	refreshMargin = 5 * time.Minute
	// 同一用户发送授权卡片的冷却时间，避免短时间内重复发送打扰用户。
	cardCooldown = 10 * time.Minute
)

// 签入 OAuth state 的上下文：空 k 表示员工授权工具（u）；k="login" 表示网页登录；k="link" 表示已登录成员绑定飞书账号（u）。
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

// 管理员工维度的飞书 OAuth 授权：工具以员工本人身份调用飞书，因此只能访问员工原有权限范围内的内容。
// 令牌落库加密并在使用时按需刷新；因 refresh_token 为单次有效，刷新流程需持有数据库行锁防并发竞争。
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

// 返回员工用于绑定飞书账号的个人主页 URL。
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

// 生成已登录成员绑定飞书账号的跳转链接；回调时会校验当前浏览器会话仍属于同一成员。
func (a *UserAuth) LinkURL(ctx context.Context, userID string) string {
	app := a.feishu.FirstApp()
	if app == nil {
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

// 按授权用途组装请求的 scope：登录和绑定仅申请基础身份权限，避免因管理员开启了开放平台未开通的工具权限而阻塞登录；
// 工具授权则动态申请租户当前已启用工具所需的全部 scope，便于管理员新开工具后员工在下次授权时补齐权限。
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

// 完成上述三种 OAuth 回调流程。signedIn 为当前网页会话成员 ID（未登录为空）：
// 绑定流程要求回调者与发起者为同一登录成员，防止绑定链接被转发给他人后误将对方飞书账号绑定到发起人名下。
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
		// 工具授权链接与特定员工绑定，若他人点开完成授权则直接拒绝。
		ident, err := a.q.IdentityOfUser(ctx, query.IdentityOfUserParams{UserID: s.U, AppID: s.A})
		if db.NoRows(err) || (err == nil && ident.ExternalID != info.OpenID) {
			return nil, &UserError{"这个授权链接不是发给你的，请让机器人重新发一个。"}
		}
		if err != nil {
			return nil, err
		}
		userID, tenantID = s.U, ident.TenantID
	}

	// 登录与绑定申请的 scope 少于工具授权；若该成员此前已有有效令牌则保留不覆盖，否则每次登录都会冲掉工具权限。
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
		// 绑定流程保留成员或管理员此前设置好的姓名，仅在头像为空时补全飞书头像。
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

// 根据飞书 open_id 查找或首次登录自动创建普通成员（member）；管理员仅通过初始化引导产生，不会因首次登录自动晋升。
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

// 将飞书账号绑定到指定成员。若该账号此前因先给机器人发消息而自动生成过临时成员记录，则将其合并到当前成员；
// 若该飞书账号已归属于其他正式成员则拒绝绑定。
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
		if err := q.UpdateUserToken(ctx, query.UpdateUserTokenParams{
			ID: row.ID, AccessToken: c.access, RefreshToken: c.refresh,
			ExpiresAt: c.expires, RefreshExpiresAt: c.refreshExpires, Scope: c.scope,
		}); err != nil {
			return err
		}
		token = tok.AccessToken
		return nil
	})
	// 令牌不可用且无法刷新时清理过期记录，确保下次调用能重新引导授权。
	if errors.Is(err, ErrNeedsAuthorization) {
		_ = a.Forget(context.WithoutCancel(ctx), userID, appID, true)
	}
	return token, err
}

// 清除被飞书拒绝的令牌以便下次重新授权；onlyExpired 为 true 时保留在此期间已被并发刷新过的新令牌。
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
	return a.q.UpsertUserToken(ctx, query.UpsertUserTokenParams{
		TenantID: tenantID, UserID: userID, AppID: appID, AccessToken: c.access,
		RefreshToken: c.refresh, ExpiresAt: c.expires, RefreshExpiresAt: c.refreshExpires, Scope: c.scope,
	})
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

func (a *UserAuth) userInfo(ctx context.Context, appID, accessToken string) (*userInfo, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.feishu.Hosts(appID).Open+"/open-apis/authen/v1/user_info", http.NoBody)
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
