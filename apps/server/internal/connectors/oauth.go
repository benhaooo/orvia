package connectors

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/modelcontextprotocol/go-sdk/oauthex"

	"orvia/internal/auth"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
)

var ErrNeedsAuthorization = errors.New("needs authorization")

type oauthConfig struct {
	Issuer                string `json:"issuer,omitempty"`
	AuthorizationEndpoint string `json:"authorizationEndpoint"`
	TokenEndpoint         string `json:"tokenEndpoint"`
	RegistrationEndpoint  string `json:"registrationEndpoint,omitempty"`
	Scopes                string `json:"scopes,omitempty"`
	Resource              string `json:"resource,omitempty"`
	ClientID              string `json:"clientId,omitempty"`
	// TokenAuth 指定向 token 端点请求时的客户端认证方式：none | client_secret_post | client_secret_basic。
	TokenAuth string `json:"tokenAuth,omitempty"`
	// Manual 为 true 表示客户端由管理员手动填写，后续不会触发动态客户端重新注册。
	Manual      bool   `json:"manual,omitempty"`
	RedirectURI string `json:"redirectUri,omitempty"`
}

var oauthHTTP = &http.Client{Timeout: 20 * time.Second}

const maxMetadataBytes = 1 << 20

func getJSON(ctx context.Context, u string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, http.NoBody)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	res, err := oauthHTTP.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: HTTP %d", u, res.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(res.Body, maxMetadataBytes)).Decode(out)
}

// discover 按 MCP 客户端规范发现授权服务器：先从 401 响应头或 well-known 路径获取受保护资源元数据，再读取授权服务器元数据；
// 不支持受保护资源元数据的旧服务则视为自身即授权服务器，若未发布元数据则回退到默认端点路径。
func discover(ctx context.Context, serverURL string) (*oauthConfig, error) {
	u, err := url.Parse(serverURL)
	if err != nil {
		return nil, err
	}
	origin := u.Scheme + "://" + u.Host
	path := strings.TrimSuffix(u.Path, "/")

	var metadataURL, scope string
	probe := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"orvia","version":"1.0"}}}`
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, serverURL, strings.NewReader(probe))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if res, err := oauthHTTP.Do(req); err == nil {
		res.Body.Close()
		if challenges, err := oauthex.ParseWWWAuthenticate(res.Header.Values("WWW-Authenticate")); err == nil {
			for _, c := range challenges {
				if strings.EqualFold(c.Scheme, "bearer") {
					metadataURL, scope = c.Params["resource_metadata"], c.Params["scope"]
				}
			}
		}
	}

	candidates := []string{}
	if metadataURL != "" {
		candidates = append(candidates, metadataURL)
	}
	if path != "" {
		candidates = append(candidates, origin+"/.well-known/oauth-protected-resource"+path)
	}
	candidates = append(candidates, origin+"/.well-known/oauth-protected-resource")
	var prm *oauthex.ProtectedResourceMetadata
	for _, c := range candidates {
		var m oauthex.ProtectedResourceMetadata
		if getJSON(ctx, c, &m) == nil && len(m.AuthorizationServers) > 0 {
			prm = &m
			break
		}
	}

	cfg := &oauthConfig{Scopes: scope, Resource: resourceOf(serverURL)}
	issuer := origin
	if prm != nil {
		issuer = strings.TrimSuffix(prm.AuthorizationServers[0], "/")
		if cfg.Scopes == "" {
			cfg.Scopes = strings.Join(prm.ScopesSupported, " ")
		}
		if prm.Resource != "" {
			cfg.Resource = prm.Resource
		}
	}
	cfg.Issuer = issuer

	iu, err := url.Parse(issuer)
	if err != nil {
		return nil, fmt.Errorf("授权服务器地址不正确：%s", issuer)
	}
	ipath := strings.TrimSuffix(iu.Path, "/")
	iorigin := iu.Scheme + "://" + iu.Host
	asCandidates := []string{iorigin + "/.well-known/oauth-authorization-server" + ipath, iorigin + "/.well-known/openid-configuration" + ipath}
	if ipath != "" {
		asCandidates = append(asCandidates, iorigin+ipath+"/.well-known/openid-configuration")
	}
	for _, c := range asCandidates {
		var m oauthex.AuthServerMeta
		if getJSON(ctx, c, &m) == nil && m.AuthorizationEndpoint != "" && m.TokenEndpoint != "" {
			cfg.AuthorizationEndpoint, cfg.TokenEndpoint, cfg.RegistrationEndpoint = m.AuthorizationEndpoint, m.TokenEndpoint, m.RegistrationEndpoint
			if cfg.Scopes == "" && prm == nil {
				cfg.Scopes = strings.Join(m.ScopesSupported, " ")
			}
			return cfg, nil
		}
	}
	if prm != nil {
		return nil, fmt.Errorf("找不到授权服务器 %s 的配置", issuer)
	}
	// 兼容旧版服务：自身作为授权服务器，使用默认端点路径。
	cfg.AuthorizationEndpoint, cfg.TokenEndpoint, cfg.RegistrationEndpoint = origin+"/authorize", origin+"/token", origin+"/register"
	return cfg, nil
}

func resourceOf(serverURL string) string {
	u, err := url.Parse(serverURL)
	if err != nil {
		return serverURL
	}
	u.Fragment = ""
	return u.String()
}

func register(ctx context.Context, cfg *oauthConfig, redirectURI string) (clientSecret string, err error) {
	if cfg.RegistrationEndpoint == "" {
		return "", errors.New("这个服务不支持自动注册客户端，请在设置里填写 Client ID 和 Client Secret")
	}
	body, _ := json.Marshal(map[string]any{
		"client_name":                "Orvia",
		"redirect_uris":              []string{redirectURI},
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
		"token_endpoint_auth_method": "none",
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.RegistrationEndpoint, strings.NewReader(string(body)))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	res, err := oauthHTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, maxMetadataBytes))
	if res.StatusCode != http.StatusOK && res.StatusCode != http.StatusCreated {
		return "", fmt.Errorf("注册客户端失败（HTTP %d）：%s", res.StatusCode, strings.TrimSpace(string(raw)))
	}
	var r struct {
		ClientID     string `json:"client_id"`
		ClientSecret string `json:"client_secret"`
		AuthMethod   string `json:"token_endpoint_auth_method"`
	}
	if err := json.Unmarshal(raw, &r); err != nil || r.ClientID == "" {
		return "", errors.New("注册客户端失败：返回里没有 client_id")
	}
	cfg.ClientID, cfg.RedirectURI = r.ClientID, redirectURI
	cfg.TokenAuth = r.AuthMethod
	if cfg.TokenAuth == "" {
		cfg.TokenAuth = "none"
		if r.ClientSecret != "" {
			cfg.TokenAuth = "client_secret_post"
		}
	}
	return r.ClientSecret, nil
}

func pkce() (verifier, challenge string) {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	verifier = base64.RawURLEncoding.EncodeToString(b)
	sum := sha256.Sum256([]byte(verifier))
	return verifier, base64.RawURLEncoding.EncodeToString(sum[:])
}

func authorizeURL(cfg *oauthConfig, redirectURI, state, challenge string) string {
	q := url.Values{
		"response_type": {"code"}, "client_id": {cfg.ClientID}, "redirect_uri": {redirectURI}, "state": {state},
		"code_challenge": {challenge}, "code_challenge_method": {"S256"},
	}
	if cfg.Resource != "" {
		q.Set("resource", cfg.Resource)
	}
	if cfg.Scopes != "" {
		q.Set("scope", cfg.Scopes)
	}
	sep := "?"
	if strings.Contains(cfg.AuthorizationEndpoint, "?") {
		sep = "&"
	}
	return cfg.AuthorizationEndpoint + sep + q.Encode()
}

type tokenResponse struct {
	AccessToken      string `json:"access_token"`
	TokenType        string `json:"token_type"`
	ExpiresIn        int64  `json:"expires_in"`
	RefreshToken     string `json:"refresh_token"`
	Scope            string `json:"scope"`
	Error            string `json:"error"`
	ErrorDescription string `json:"error_description"`
}

func tokenRequest(ctx context.Context, cfg *oauthConfig, clientSecret string, form url.Values) (*tokenResponse, error) {
	form.Set("client_id", cfg.ClientID)
	if cfg.Resource != "" {
		form.Set("resource", cfg.Resource)
	}
	if clientSecret != "" && cfg.TokenAuth != "client_secret_basic" {
		form.Set("client_secret", clientSecret)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.TokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	if clientSecret != "" && cfg.TokenAuth == "client_secret_basic" {
		req.SetBasicAuth(url.QueryEscape(cfg.ClientID), url.QueryEscape(clientSecret))
	}
	res, err := oauthHTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, maxMetadataBytes))
	var t tokenResponse
	if strings.Contains(res.Header.Get("Content-Type"), "application/x-www-form-urlencoded") {
		v, _ := url.ParseQuery(string(raw))
		t = tokenResponse{
			AccessToken: v.Get("access_token"), TokenType: v.Get("token_type"), RefreshToken: v.Get("refresh_token"),
			Scope: v.Get("scope"), Error: v.Get("error"), ErrorDescription: v.Get("error_description"),
		}
		t.ExpiresIn, _ = strconv.ParseInt(v.Get("expires_in"), 10, 64) // 缺省或格式不对时按 0 处理：不知道何时过期。
	} else if err := json.Unmarshal(raw, &t); err != nil {
		return nil, fmt.Errorf("token: HTTP %d", res.StatusCode)
	}
	if t.Error != "" || t.AccessToken == "" {
		why := t.Error
		if t.ErrorDescription != "" {
			why += "：" + t.ErrorDescription
		}
		if why == "" {
			why = fmt.Sprintf("HTTP %d", res.StatusCode)
		}
		return nil, fmt.Errorf("token: %s", why)
	}
	return &t, nil
}

// oauthState 签名后放入授权请求的 state 参数；因会经过浏览器中转，PKCE verifier 需额外加密。
type oauthState struct {
	C string `json:"c"`
	U string `json:"u"`
	V string `json:"v,omitempty"`
}

const refreshMargin = 2 * time.Minute

func (s *Service) RedirectURI() string { return s.publicURL + "/api/connectors/oauth/callback" }

// StartLink 生成单个员工的连接器授权入口链接，有效期 30 分钟；访问时需以该员工本人身份登录网页端。
func (s *Service) StartLink(connectorID, userID string) string {
	return s.publicURL + "/api/connectors/oauth/start?s=" + s.box.Sign(map[string]any{"c": connectorID, "u": userID}, 30*time.Minute)
}

func (s *Service) VerifyStart(token string) (connectorID, userID string, ok bool) {
	var st oauthState
	if !s.box.Verify(token, &st) || st.C == "" || st.U == "" {
		return "", "", false
	}
	return st.C, st.U, true
}

func (s *Service) oauthOf(ctx context.Context, c *query.Connector) (*oauthConfig, string, error) {
	cred := s.credential(c)
	var cfg oauthConfig
	if len(c.Oauth) > 0 && string(c.Oauth) != "null" {
		_ = json.Unmarshal(c.Oauth, &cfg)
	}
	if cfg.AuthorizationEndpoint != "" && cfg.ClientID != "" && (cfg.Manual || cfg.RedirectURI == s.RedirectURI()) {
		return &cfg, cred.ClientSecret, nil
	}
	found, err := discover(ctx, c.Url)
	if err != nil {
		return nil, "", err
	}
	if cfg.Manual && cfg.ClientID != "" {
		found.ClientID, found.Manual, found.TokenAuth = cfg.ClientID, true, cfg.TokenAuth
		if found.TokenAuth == "" {
			found.TokenAuth = "client_secret_post"
		}
	} else {
		secret, err := register(ctx, found, s.RedirectURI())
		if err != nil {
			return nil, "", err
		}
		cred.ClientSecret = secret
	}
	raw, _ := json.Marshal(found)
	sealed := s.seal(cred)
	if err := s.q.SetConnectorOAuth(ctx, query.SetConnectorOAuthParams{ID: c.ID, Oauth: raw, Credential: sealed}); err != nil {
		return nil, "", err
	}
	c.Oauth, c.Credential = raw, sealed
	return found, cred.ClientSecret, nil
}

func (s *Service) AuthorizeURL(ctx context.Context, connectorID, userID string) (string, error) {
	c, err := s.q.ConnectorByID(ctx, connectorID)
	if err != nil {
		return "", err
	}
	if c.Auth != AuthUserOAuth {
		return "", errors.New("这个连接器不需要员工授权")
	}
	cfg, _, err := s.oauthOf(ctx, &c)
	if err != nil {
		return "", err
	}
	verifier, challenge := pkce()
	state := s.box.Sign(map[string]any{"c": c.ID, "u": userID, "v": s.box.Encrypt(verifier)}, 15*time.Minute)
	return authorizeURL(cfg, s.RedirectURI(), state, challenge), nil
}

// CompleteAuthorization 处理授权服务器跳回的回调。state 的签名只证明这次授权是替谁发起的；跳到授权服务器的地址可以被转发，
// 别人打开后用自己的账号同意，他的令牌就会存到发起人名下。所以还要求当前登录的成员（me，未登录为 nil）就是发起人，并且在换令牌之前检查。
func (s *Service) CompleteAuthorization(ctx context.Context, me *auth.User, code, state string) (string, error) {
	var st oauthState
	if !s.box.Verify(state, &st) || st.V == "" {
		return "", errors.New("授权链接已过期，请重新发起")
	}
	if me == nil || me.ID != st.U {
		return "", errors.New("请用发起授权的账号登录 Orvia 后，回到对话里重新发起授权")
	}
	verifier, err := s.box.Decrypt(st.V)
	if err != nil {
		return "", errors.New("授权链接已过期，请重新发起")
	}
	c, err := s.get(ctx, me.TenantID, st.C)
	if err != nil {
		return "", errors.New("连接器已被删除")
	}
	cfg, secret, err := s.oauthOf(ctx, c)
	if err != nil {
		return "", err
	}
	tok, err := tokenRequest(ctx, cfg, secret, url.Values{
		"grant_type": {"authorization_code"}, "code": {code},
		"redirect_uri": {s.RedirectURI()}, "code_verifier": {verifier},
	})
	if err != nil {
		return "", err
	}
	if err := s.saveToken(ctx, s.q, c.ID, me.ID, c.TenantID, tok); err != nil {
		return "", err
	}
	return c.Name, nil
}

func (s *Service) saveToken(ctx context.Context, q *query.Queries, connectorID, userID, tenantID string, tok *tokenResponse) error {
	p := query.UpsertConnectorTokenParams{
		ConnectorID: connectorID, UserID: userID, TenantID: tenantID,
		AccessToken: s.box.Encrypt(tok.AccessToken), Scope: tok.Scope,
	}
	if tok.RefreshToken != "" {
		r := s.box.Encrypt(tok.RefreshToken)
		p.RefreshToken = &r
	}
	if tok.ExpiresIn > 0 {
		t := time.Now().Add(time.Duration(tok.ExpiresIn) * time.Second)
		p.ExpiresAt = &t
	}
	return q.UpsertConnectorToken(ctx, p)
}

// accessToken 获取员工在指定连接器上的访问令牌，临近过期时自动刷新；
// 若未授权或刷新失败则删除既有授权记录并返回 ErrNeedsAuthorization。
func (s *Service) accessToken(ctx context.Context, c *query.Connector, userID string) (string, error) {
	var token string
	err := db.Tx(ctx, s.pool, func(tx pgx.Tx) error {
		q := query.New(tx)
		row, err := q.LockConnectorToken(ctx, query.LockConnectorTokenParams{ConnectorID: c.ID, UserID: userID})
		if db.NoRows(err) {
			return ErrNeedsAuthorization
		}
		if err != nil {
			return err
		}
		if row.ExpiresAt == nil || time.Until(*row.ExpiresAt) > refreshMargin {
			token, err = s.box.Decrypt(row.AccessToken)
			return err
		}
		if row.RefreshToken == nil {
			return ErrNeedsAuthorization
		}
		rt, err := s.box.Decrypt(*row.RefreshToken)
		if err != nil {
			return ErrNeedsAuthorization
		}
		cfg, secret, err := s.oauthOf(ctx, c)
		if err != nil {
			return err
		}
		tok, err := tokenRequest(ctx, cfg, secret, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {rt}})
		if err != nil {
			return ErrNeedsAuthorization
		}
		if tok.RefreshToken == "" {
			tok.RefreshToken = rt
		}
		if err := s.saveToken(ctx, q, c.ID, userID, c.TenantID, tok); err != nil {
			return err
		}
		token = tok.AccessToken
		return nil
	})
	if errors.Is(err, ErrNeedsAuthorization) {
		_, _ = s.q.DeleteConnectorToken(context.WithoutCancel(ctx), query.DeleteConnectorTokenParams{ConnectorID: c.ID, UserID: userID})
	}
	return token, err
}
