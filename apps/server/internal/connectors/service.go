package connectors

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"orvia/internal/feishu"
	"orvia/internal/platform/apperr"
	"orvia/internal/platform/crypto"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
	"orvia/internal/platform/tooldesc"
)

type Service struct {
	pool      *db.Pool
	q         *query.Queries
	box       *crypto.Box
	feishu    *feishu.Service
	publicURL string

	mu         sync.Mutex
	cardSentAt map[string]time.Time
}

func New(pool *db.Pool, box *crypto.Box, fs *feishu.Service, publicURL string) *Service {
	return &Service{pool: pool, q: query.New(pool), box: box, feishu: fs, publicURL: publicURL, cardSentAt: map[string]time.Time{}}
}

type credential struct {
	Header       string `json:"header,omitempty"`
	Value        string `json:"value,omitempty"`
	ClientSecret string `json:"clientSecret,omitempty"`
	Key          string `json:"key,omitempty"`
}

func (s *Service) credential(c *query.Connector) credential {
	var cr credential
	if c.Credential == nil {
		return cr
	}
	plain, err := s.box.Decrypt(*c.Credential)
	if err != nil {
		slog.Warn("connector credential", "connector", c.ID, "err", err)
		return cr
	}
	_ = json.Unmarshal([]byte(plain), &cr)
	return cr
}

func (s *Service) seal(cr credential) *string {
	if cr == (credential{}) {
		return nil
	}
	b, _ := json.Marshal(cr)
	sealed := s.box.Encrypt(string(b))
	return &sealed
}

type Access struct {
	All         bool         `json:"all"`
	Users       []string     `json:"users,omitempty"`
	Departments []Department `json:"departments,omitempty"`
}

type Department struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func parseAccess(raw json.RawMessage) Access {
	a := Access{All: true}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &a)
	}
	return a
}

type View struct {
	ID string `json:"id"`
	// Kind is "mcp", or the native pack's name ("feishu"): no address, credentials or test, and it can't be deleted.
	Kind           string         `json:"kind"`
	Slug           string         `json:"slug"`
	Name           string         `json:"name"`
	Description    string         `json:"description"`
	Template       *string        `json:"template"`
	URL            string         `json:"url"`
	Transport      string         `json:"transport"`
	Auth           string         `json:"auth"`
	Instructions   string         `json:"instructions"`
	TimeoutSeconds int32          `json:"timeoutSeconds"`
	Access         Access         `json:"access"`
	Enabled        bool           `json:"enabled"`
	Status         string         `json:"status"`
	StatusDetail   *string        `json:"statusDetail"`
	CheckedAt      *time.Time     `json:"checkedAt"`
	ToolsChanged   bool           `json:"toolsChanged"`
	CreatedAt      time.Time      `json:"createdAt"`
	UpdatedAt      time.Time      `json:"updatedAt"`
	Credential     CredentialView `json:"credential"`
	OAuth          *OAuthView     `json:"oauth,omitempty"`
	Stats          *Stats         `json:"stats,omitempty"`
	// IconURL is a picture the admin linked; null shows the template's icon.
	IconURL *string `json:"iconUrl"`
}

type CredentialView struct {
	Header          string `json:"header,omitempty"`
	ValueHint       string `json:"valueHint,omitempty"`
	HasClientSecret bool   `json:"hasClientSecret,omitempty"`
	IdentityKey     string `json:"identityKey,omitempty"`
}

type OAuthView struct {
	ClientID              string `json:"clientId,omitempty"`
	Manual                bool   `json:"manual"`
	AuthorizationEndpoint string `json:"authorizationEndpoint,omitempty"`
}

type Stats struct {
	ToolCount    int32 `json:"toolCount"`
	EnabledTools int32 `json:"enabledTools"`
	NewTools     int32 `json:"newTools"`
	Grants       int32 `json:"grants"`
	Calls7d      int32 `json:"calls7d"`
}

func hint(v string) string {
	if utf8.RuneCountInString(v) <= 8 {
		return "••••"
	}
	r := []rune(v)
	return "••••" + string(r[len(r)-4:])
}

func (s *Service) view(c query.Connector, withKey bool) View {
	v := View{ID: c.ID, Kind: c.Kind, Slug: c.Slug, Name: c.Name, Description: c.Description, Template: c.Template, URL: c.Url, Transport: c.Transport,
		Auth: c.Auth, Instructions: c.Instructions, TimeoutSeconds: c.TimeoutSeconds, Access: parseAccess(c.Access), Enabled: c.Enabled,
		Status: c.Status, StatusDetail: c.StatusDetail, CheckedAt: c.CheckedAt, ToolsChanged: c.ToolsChanged, CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt,
		IconURL: c.IconUrl}
	if IsPack(&c) {
		v.Status, v.StatusDetail = "ok", nil
		if !s.packReady(c.TenantID) {
			detail := "还没有接入飞书，到「接入」里接好飞书应用后这些工具才能用"
			v.Status, v.StatusDetail = "error", &detail
		}
		return v
	}
	cr := s.credential(&c)
	switch c.Auth {
	case AuthShared:
		v.Credential.Header = cr.Header
		if cr.Value != "" {
			v.Credential.ValueHint = hint(cr.Value)
		}
	case AuthUserOAuth:
		var o oauthConfig
		if len(c.Oauth) > 0 {
			_ = json.Unmarshal(c.Oauth, &o)
		}
		v.OAuth = &OAuthView{ClientID: o.ClientID, Manual: o.Manual, AuthorizationEndpoint: o.AuthorizationEndpoint}
		v.Credential.HasClientSecret = cr.ClientSecret != ""
	case AuthIdentity:
		if withKey {
			v.Credential.IdentityKey = cr.Key
		}
	}
	return v
}

func (s *Service) List(ctx context.Context, tenantID string) ([]View, error) {
	rows, err := s.q.TenantConnectors(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	out := make([]View, len(rows))
	for i, r := range rows {
		out[i] = s.view(r.Connector, false)
		out[i].Stats = &Stats{ToolCount: r.ToolCount, EnabledTools: r.EnabledTools, NewTools: r.NewTools, Grants: r.Grants, Calls7d: r.Calls7d}
	}
	return out, nil
}

type ToolView struct {
	Name        string          `json:"name"`
	Key         string          `json:"key"`
	Title       string          `json:"title"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
	ReadOnly    bool            `json:"readOnly"`
	Destructive bool            `json:"destructive"`
	Label       string          `json:"label"`
	Note        string          `json:"note"`
	Enabled     bool            `json:"enabled"`
	Confirm     bool            `json:"confirm"`
	IsNew       bool            `json:"isNew"`
	Removed     bool            `json:"removed"`
}

type Usage struct {
	Agents []AgentUse `json:"agents"`
	Calls  int32      `json:"calls"`
	Errors int32      `json:"errors"`
	People int32      `json:"people"`
	Grants int        `json:"grants"`
}

type AgentUse struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Tools int    `json:"tools"`
}

type Detail struct {
	View
	Tools          []ToolView `json:"tools"`
	Usage          Usage      `json:"usage"`
	RedirectURI    string     `json:"redirectUri"`
	IdentityHeader string     `json:"identityHeader"`
}

func (s *Service) get(ctx context.Context, tenantID, id string) (*query.Connector, error) {
	c, err := s.q.TenantConnector(ctx, query.TenantConnectorParams{ID: id, TenantID: tenantID})
	if db.NoRows(err) {
		return nil, apperr.ErrNotFound
	}
	return &c, err
}

func (s *Service) Detail(ctx context.Context, tenantID, id string) (*Detail, error) {
	c, err := s.get(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	d := &Detail{View: s.view(*c, true), RedirectURI: s.RedirectURI(), IdentityHeader: IdentityHeader, Tools: []ToolView{}}
	rows, err := s.q.ConnectorTools(ctx, c.ID)
	if err != nil {
		return nil, err
	}
	keys := map[string]bool{}
	for _, t := range rows {
		d.Tools = append(d.Tools, ToolView{Name: t.Name, Key: t.Key, Title: t.Title, Description: t.Description, InputSchema: t.InputSchema,
			ReadOnly: t.ReadOnly, Destructive: t.Destructive, Label: t.Label, Note: t.Note, Enabled: t.Enabled, Confirm: t.Confirm,
			IsNew: t.IsNew, Removed: t.RemovedAt != nil})
		keys[t.Key] = true
	}
	agents, err := s.q.Agents(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	d.Usage.Agents = []AgentUse{}
	for _, a := range agents {
		var names []string
		_ = json.Unmarshal(a.Tools, &names)
		n := 0
		for _, x := range names {
			if keys[x] {
				n++
			}
		}
		if n > 0 {
			d.Usage.Agents = append(d.Usage.Agents, AgentUse{ID: a.ID, Name: a.Name, Tools: n})
		}
	}
	u, err := s.q.ConnectorUsage(ctx, query.ConnectorUsageParams{TenantID: tenantID, Days: 7, ConnectorID: c.ID})
	if err != nil {
		return nil, err
	}
	d.Usage.Calls, d.Usage.Errors, d.Usage.People = u.Calls, u.Errors, u.People
	list, err := s.q.TenantConnectors(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	for _, r := range list {
		if r.Connector.ID == c.ID {
			d.Usage.Grants = int(r.Grants)
		}
	}
	return d, nil
}

// Input creates a connector, or changes some of its settings (absent fields stay).
type Input struct {
	Name           *string `json:"name"`
	Slug           *string `json:"slug"`
	Description    *string `json:"description"`
	Template       *string `json:"template"`
	URL            *string `json:"url"`
	Transport      *string `json:"transport"`
	Auth           *string `json:"auth"`
	Header         *string `json:"header"`
	Value          *string `json:"value"`
	ClientID       *string `json:"clientId"`
	ClientSecret   *string `json:"clientSecret"`
	Instructions   *string `json:"instructions"`
	TimeoutSeconds *int32  `json:"timeoutSeconds"`
	Access         *Access `json:"access"`
	Enabled        *bool   `json:"enabled"`
	RegenerateKey  bool    `json:"regenerateKey"`
	// IconURL: absent keeps it, empty goes back to the template's icon.
	IconURL *string `json:"iconUrl"`
}

var (
	slugRe   = regexp.MustCompile(`^[a-z][a-z0-9_]{1,23}$`)
	headerRe = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)
)

func validIconURL(raw string) (*string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || len(raw) > 2000 {
		return nil, apperr.Invalidf("图标链接要以 http:// 或 https:// 开头")
	}
	return &raw, nil
}

func validSlug(slug string) bool {
	return slugRe.MatchString(slug) && !strings.Contains(slug, "__") && !strings.HasSuffix(slug, "_") && !reserved[slug]
}

// validURL allows https anywhere and plain http only for internal addresses (private deployments).
func validURL(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return apperr.Invalidf("服务地址不正确，应以 https:// 开头")
	}
	if u.Scheme == "http" && !internalHost(u.Hostname()) {
		return apperr.Invalidf("公网地址必须用 https；只有内网地址可以用 http")
	}
	return nil
}

func internalHost(host string) bool {
	if host == "localhost" || !strings.Contains(host, ".") {
		return true
	}
	for _, suffix := range []string{".local", ".internal", ".lan", ".corp", ".intranet", ".localhost"} {
		if strings.HasSuffix(host, suffix) {
			return true
		}
	}
	ip := net.ParseIP(host)
	return ip != nil && (ip.IsPrivate() || ip.IsLoopback())
}

func trimmed(p *string) string {
	if p == nil {
		return ""
	}
	return strings.TrimSpace(*p)
}

type row struct {
	name, description, url, transport, auth, instructions string
	timeout                                               int32
	access                                                Access
	enabled                                               bool
	cred                                                  credential
	oauth                                                 oauthConfig
	iconURL                                               *string
}

func (s *Service) apply(r *row, in Input) error {
	if in.Name != nil {
		r.name = trimmed(in.Name)
	}
	if r.name == "" || utf8.RuneCountInString(r.name) > 40 {
		return apperr.Invalidf("名称必填，最多 40 个字")
	}
	if in.Description != nil {
		r.description = trimmed(in.Description)
		if utf8.RuneCountInString(r.description) > 200 {
			return apperr.Invalidf("备注最多 200 个字")
		}
	}
	urlChanged, authChanged := false, false
	if in.URL != nil {
		u := trimmed(in.URL)
		urlChanged = u != r.url
		r.url = u
	}
	if err := validURL(r.url); err != nil {
		return err
	}
	if in.Transport != nil {
		r.transport = *in.Transport
	}
	if !transports[r.transport] {
		return apperr.Invalidf("协议不正确")
	}
	if in.Auth != nil {
		authChanged = *in.Auth != r.auth
		r.auth = *in.Auth
	}
	if !authModes[r.auth] {
		return apperr.Invalidf("身份方式不正确")
	}
	if in.Instructions != nil {
		r.instructions = strings.TrimSpace(*in.Instructions)
		if utf8.RuneCountInString(r.instructions) > 4000 {
			return apperr.Invalidf("连接器说明最多 4000 字")
		}
	}
	if in.TimeoutSeconds != nil {
		r.timeout = *in.TimeoutSeconds
	}
	if r.timeout < 5 || r.timeout > 300 {
		return apperr.Invalidf("超时时间要在 5 到 300 秒之间")
	}
	if in.Access != nil {
		a := *in.Access
		if len(a.Users) > 1000 || len(a.Departments) > 500 {
			return apperr.Invalidf("可用范围太大了")
		}
		if !a.All && len(a.Users) == 0 && len(a.Departments) == 0 {
			return apperr.Invalidf("请选择可以使用的成员或部门")
		}
		if a.All {
			a.Users, a.Departments = nil, nil
		}
		r.access = a
	}
	if in.Enabled != nil {
		r.enabled = *in.Enabled
	}
	if in.IconURL != nil {
		icon, err := validIconURL(*in.IconURL)
		if err != nil {
			return err
		}
		r.iconURL = icon
	}

	if authChanged {
		// Secrets of another way of authenticating don't carry over.
		r.cred, r.oauth = credential{}, oauthConfig{}
	}
	if urlChanged && !r.oauth.Manual {
		r.oauth = oauthConfig{}
	} else if urlChanged {
		r.oauth = oauthConfig{ClientID: r.oauth.ClientID, Manual: true, TokenAuth: r.oauth.TokenAuth}
	}
	switch r.auth {
	case AuthShared:
		if in.Header != nil {
			r.cred.Header = trimmed(in.Header)
		}
		if r.cred.Header == "" {
			r.cred.Header = "Authorization"
		}
		if !headerRe.MatchString(r.cred.Header) {
			return apperr.Invalidf("请求头名称不正确")
		}
		if v := trimmed(in.Value); v != "" {
			r.cred.Value = v
		}
		if r.cred.Value == "" {
			return apperr.Invalidf("请填写请求头的值")
		}
	case AuthUserOAuth:
		if in.ClientID != nil {
			id := trimmed(in.ClientID)
			if id == "" {
				r.oauth, r.cred.ClientSecret = oauthConfig{}, ""
			} else if id != r.oauth.ClientID || !r.oauth.Manual {
				r.oauth = oauthConfig{ClientID: id, Manual: true}
				r.cred.ClientSecret = ""
			}
		}
		if v := trimmed(in.ClientSecret); v != "" && r.oauth.Manual {
			r.cred.ClientSecret = v
		}
		if r.oauth.Manual {
			r.oauth.TokenAuth = "none"
			if r.cred.ClientSecret != "" {
				r.oauth.TokenAuth = "client_secret_post"
			}
		}
	case AuthIdentity:
		if r.cred.Key == "" || in.RegenerateKey {
			r.cred.Key = newIdentityKey()
		}
	}
	return nil
}

func (r *row) oauthJSON() json.RawMessage {
	if r.oauth == (oauthConfig{}) {
		return nil
	}
	b, _ := json.Marshal(r.oauth)
	return b
}

func (s *Service) Create(ctx context.Context, tenantID string, in Input) (*View, error) {
	slug := trimmed(in.Slug)
	if !validSlug(slug) {
		return nil, apperr.Invalidf("标识只能用小写字母、数字和下划线，以字母开头，2 到 24 个字符")
	}
	r := &row{transport: "auto", auth: AuthNone, timeout: 60, access: Access{All: true}, enabled: true}
	if err := s.apply(r, in); err != nil {
		return nil, err
	}
	var template *string
	if t := trimmed(in.Template); t != "" {
		template = &t
	}
	access, _ := json.Marshal(r.access)
	c, err := s.q.CreateConnector(ctx, query.CreateConnectorParams{TenantID: tenantID, Slug: slug, Name: r.name, Description: r.description,
		Template: template, Url: r.url, Transport: r.transport, Auth: r.auth, Credential: s.seal(r.cred), Oauth: r.oauthJSON(),
		Instructions: r.instructions, TimeoutSeconds: r.timeout, Access: access, Enabled: r.enabled})
	if db.UniqueViolation(err) {
		return nil, apperr.Invalidf("标识「%s」已经被别的连接器用了", slug)
	}
	if err != nil {
		return nil, err
	}
	v := s.view(c, true)
	return &v, nil
}

func (s *Service) Update(ctx context.Context, tenantID, id string, in Input) (*Detail, error) {
	c, err := s.get(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	r := &row{name: c.Name, description: c.Description, url: c.Url, transport: c.Transport, auth: c.Auth, instructions: c.Instructions,
		timeout: c.TimeoutSeconds, access: parseAccess(c.Access), enabled: c.Enabled, cred: s.credential(c), iconURL: c.IconUrl}
	if len(c.Oauth) > 0 {
		_ = json.Unmarshal(c.Oauth, &r.oauth)
	}
	wasOAuth := c.Auth == AuthUserOAuth
	if IsPack(c) {
		// A pack's address, credentials and name are Orvia's; the admin decides whether it's on, who sees it, and
		// what the model is told.
		in = Input{Enabled: in.Enabled, Access: in.Access, Instructions: in.Instructions, IconURL: in.IconURL}
		// apply checks an MCP server's address and auth; a pack has neither, so give it ones that pass and put
		// the real ones back after.
		r.url, r.auth = "https://orvia.invalid", AuthNone
	}
	if err := s.apply(r, in); err != nil {
		return nil, err
	}
	if IsPack(c) {
		r.url, r.auth = c.Url, c.Auth
	}
	access, _ := json.Marshal(r.access)
	if _, err := s.q.UpdateConnector(ctx, query.UpdateConnectorParams{ID: c.ID, TenantID: tenantID, Name: r.name, Description: r.description,
		Url: r.url, Transport: r.transport, Auth: r.auth, Credential: s.seal(r.cred), Oauth: r.oauthJSON(), Instructions: r.instructions,
		TimeoutSeconds: r.timeout, Access: access, Enabled: r.enabled, IconUrl: r.iconURL}); err != nil {
		return nil, err
	}
	if wasOAuth && r.auth != AuthUserOAuth {
		if err := s.q.DeleteConnectorTokens(ctx, c.ID); err != nil {
			return nil, err
		}
	}
	return s.Detail(ctx, tenantID, id)
}

func (s *Service) Delete(ctx context.Context, tenantID, id string) error {
	c, err := s.get(ctx, tenantID, id)
	if err != nil {
		return err
	}
	if IsPack(c) {
		return apperr.Invalidf("「%s」跟着「接入」走，不能单独删除；不想用可以停用", c.Name)
	}
	return db.Tx(ctx, s.pool, func(tx pgx.Tx) error {
		q := query.New(tx)
		rows, err := q.ConnectorTools(ctx, c.ID)
		if err != nil {
			return err
		}
		keys := make([]string, len(rows))
		for i, t := range rows {
			keys[i] = t.Key
		}
		if len(keys) > 0 {
			if err := q.RemoveToolsFromAgents(ctx, query.RemoveToolsFromAgentsParams{TenantID: tenantID, Keys: keys}); err != nil {
				return err
			}
		}
		_, err = q.DeleteConnector(ctx, query.DeleteConnectorParams{ID: c.ID, TenantID: tenantID})
		return err
	})
}

type ToolUpdate struct {
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
	Label   string `json:"label"`
	Note    string `json:"note"`
	Confirm bool   `json:"confirm"`
}

func (s *Service) UpdateTools(ctx context.Context, tenantID, id string, updates []ToolUpdate) (*Detail, error) {
	c, err := s.get(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	err = db.Tx(ctx, s.pool, func(tx pgx.Tx) error {
		q := query.New(tx)
		for _, u := range updates {
			label := strings.TrimSpace(u.Label)
			if label == "" || utf8.RuneCountInString(label) > 40 {
				return apperr.Invalidf("工具的中文名必填，最多 40 个字")
			}
			note := strings.TrimSpace(u.Note)
			if utf8.RuneCountInString(note) > 1000 {
				return apperr.Invalidf("补充说明最多 1000 字")
			}
			if _, err := q.UpdateConnectorTool(ctx, query.UpdateConnectorToolParams{ConnectorID: c.ID, Name: u.Name, Enabled: u.Enabled,
				Label: label, Note: note, Confirm: u.Confirm}); err != nil {
				return err
			}
		}
		if err := q.SeenConnectorTools(ctx, c.ID); err != nil {
			return err
		}
		return q.SetConnectorToolsChanged(ctx, query.SetConnectorToolsChangedParams{ID: c.ID, Changed: false})
	})
	if err != nil {
		return nil, err
	}
	return s.Detail(ctx, tenantID, id)
}

type TestResult struct {
	OK        bool   `json:"ok"`
	Error     string `json:"error,omitempty"`
	NeedsAuth bool   `json:"needsAuth,omitempty"`
	AuthURL   string `json:"authUrl,omitempty"`
	Server    string `json:"server,omitempty"`
	Transport string `json:"transport,omitempty"`
	Tools     int    `json:"tools"`
	Added     int    `json:"added"`
	Removed   int    `json:"removed"`
}

func (s *Service) PersonOf(ctx context.Context, tenantID, userID, name string) Person {
	p := Person{UserID: userID, Name: name, TenantID: tenantID}
	if x, err := s.q.PersonExtras(ctx, userID); err == nil {
		if x.Email != nil {
			p.Email = *x.Email
		}
		p.SSOIssuer, p.SSOSubject = x.SsoIssuer, x.SsoSubject
	}
	if id, err := s.q.IdentityForConnector(ctx, userID); err == nil {
		p.FeishuAppID, p.FeishuOpenID = id.AppID, id.ExternalID
		if id.UnionID != nil {
			p.FeishuUnion = *id.UnionID
		}
	}
	return p
}

func (s *Service) Test(ctx context.Context, tenantID, id string, me Person) (*TestResult, error) {
	c, err := s.get(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	if IsPack(c) {
		if !s.packReady(tenantID) {
			return &TestResult{Error: "还没有接入飞书"}, nil
		}
		if err := s.syncFeishuPack(ctx, tenantID); err != nil {
			return nil, err
		}
		return &TestResult{OK: true, Server: "Orvia", Tools: len(feishu.Pack)}, nil
	}
	return s.check(ctx, c, me, true)
}

// packReady: the platform a pack works through is connected for this tenant.
func (s *Service) packReady(tenantID string) bool {
	for _, a := range s.feishu.Apps() {
		if a.TenantID == tenantID {
			return true
		}
	}
	return false
}

func (s *Service) check(ctx context.Context, c *query.Connector, p Person, byPerson bool) (*TestResult, error) {
	res := &TestResult{}
	var checkedBy *string
	if byPerson && c.Auth == AuthUserOAuth {
		checkedBy = &p.UserID
	}
	record := func(ok bool, detail string) {
		status, d := "ok", (*string)(nil)
		if !ok {
			status, d = "error", &detail
		}
		if err := s.q.SetConnectorStatus(context.WithoutCancel(ctx), query.SetConnectorStatusParams{ID: c.ID, Status: status, Detail: d,
			CheckedBy: checkedBy}); err != nil {
			slog.Warn("connector status", "err", err)
		}
	}
	if c.Auth == AuthUserOAuth {
		if _, err := s.accessToken(ctx, c, p.UserID); errors.Is(err, ErrNeedsAuthorization) {
			res.NeedsAuth, res.AuthURL = true, s.StartLink(c.ID, p.UserID)
			return res, nil
		} else if err != nil {
			res.Error = cleanError(err, c.Url)
			record(false, res.Error)
			return res, nil
		}
	}
	needsAuth := &atomic.Bool{}
	sess, err := connect(ctx, endpoint{URL: c.Url, Transport: c.Transport, Header: s.headerFunc(c, p, needsAuth),
		Timeout: time.Duration(c.TimeoutSeconds) * time.Second})
	if err != nil {
		if c.Auth == AuthUserOAuth && (errors.Is(err, errUnauthorized) || needsAuth.Load()) {
			_, _ = s.q.DeleteConnectorToken(ctx, query.DeleteConnectorTokenParams{ConnectorID: c.ID, UserID: p.UserID})
			res.NeedsAuth, res.AuthURL = true, s.StartLink(c.ID, p.UserID)
			return res, nil
		}
		res.Error = cleanError(err, c.Url)
		if errors.Is(err, errUnauthorized) {
			res.Error = "服务拒绝了请求（HTTP 401），请检查凭据"
		}
		record(false, res.Error)
		return res, nil
	}
	defer sess.Close()
	res.Transport = sess.transport
	if init := sess.cs.InitializeResult(); init != nil {
		if init.ServerInfo != nil {
			res.Server = init.ServerInfo.Name
		}
		if init.Instructions != "" {
			_ = s.q.SetConnectorInstructions(ctx, query.SetConnectorInstructionsParams{ID: c.ID, Instructions: cutRunes(init.Instructions, 4000)})
		}
	}
	list, err := listTools(ctx, sess)
	if err != nil {
		res.Error = "读取工具列表失败：" + cleanError(err, c.Url)
		record(false, res.Error)
		return res, nil
	}
	added, removed, err := s.sync(ctx, c, list)
	if err != nil {
		return nil, err
	}
	res.OK, res.Tools, res.Added, res.Removed = true, len(list), added, removed
	record(true, "")
	return res, nil
}

func cutRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9_-]`)

// toolKey is the name the model sees: slug__name, made safe for every model API (letters, digits, _ and -, at most
// 64). A name that had to change gets a short hash so two tools never collide.
func toolKey(slug, name string) string {
	safe := unsafeName.ReplaceAllString(name, "_")
	key := slug + "__" + safe
	if safe == name && len(key) <= 64 {
		return key
	}
	sum := sha1.Sum([]byte(name))
	suffix := "_" + hex.EncodeToString(sum[:])[:6]
	room := 64 - len(slug) - 2 - len(suffix)
	if len(safe) > room {
		safe = safe[:room]
	}
	return slug + "__" + safe + suffix
}

// sync stores the server's tools: new ones arrive disabled, missing ones are marked removed, the admin's settings stay.
func (s *Service) sync(ctx context.Context, c *query.Connector, list []*mcp.Tool) (added, removed int, err error) {
	err = db.Tx(ctx, s.pool, func(tx pgx.Tx) error {
		q := query.New(tx)
		before, err := q.ConnectorTools(ctx, c.ID)
		if err != nil {
			return err
		}
		first := len(before) == 0
		names := []string{}
		for _, t := range list {
			if t == nil || t.Name == "" {
				continue
			}
			names = append(names, t.Name)
			title := t.Title
			readOnly, destructive := false, false
			if a := t.Annotations; a != nil {
				readOnly = a.ReadOnlyHint
				destructive = a.DestructiveHint != nil && *a.DestructiveHint
				if title == "" {
					title = a.Title
				}
			}
			label := title
			if label == "" {
				label = t.Name
			}
			schema, _ := json.Marshal(t.InputSchema)
			if len(schema) == 0 || string(schema) == "null" {
				schema = json.RawMessage(`{"type":"object"}`)
			}
			meta, _ := json.Marshal(tooldesc.FromMeta(t.Meta))
			r, err := q.UpsertConnectorTool(ctx, query.UpsertConnectorToolParams{ConnectorID: c.ID, Name: t.Name, Key: toolKey(c.Slug, t.Name),
				Title: title, Description: cutRunes(t.Description, 4000), InputSchema: schema, ReadOnly: readOnly, Destructive: destructive,
				Label: cutRunes(label, 40), Confirm: !readOnly, Meta: meta})
			if err != nil {
				return err
			}
			if r.Inserted {
				added++
			}
		}
		n, err := q.RemoveMissingConnectorTools(ctx, query.RemoveMissingConnectorToolsParams{ConnectorID: c.ID, Names: names})
		if err != nil {
			return err
		}
		removed = int(n)
		if first {
			return q.SeenConnectorTools(ctx, c.ID)
		}
		if added > 0 || removed > 0 {
			return q.SetConnectorToolsChanged(ctx, query.SetConnectorToolsChangedParams{ID: c.ID, Changed: true})
		}
		return nil
	})
	return added, removed, err
}

func (s *Service) headerFunc(c *query.Connector, p Person, needsAuth *atomic.Bool) func(context.Context) (http.Header, error) {
	cred := s.credential(c)
	switch c.Auth {
	case AuthShared:
		h := http.Header{}
		h.Set(cred.Header, cred.Value)
		return func(context.Context) (http.Header, error) { return h, nil }
	case AuthIdentity:
		return func(context.Context) (http.Header, error) {
			h := http.Header{}
			h.Set(IdentityHeader, signIdentity(cred.Key, c.Url, p, time.Now()))
			return h, nil
		}
	case AuthUserOAuth:
		return func(ctx context.Context) (http.Header, error) {
			tok, err := s.accessToken(ctx, c, p.UserID)
			if err != nil {
				if errors.Is(err, ErrNeedsAuthorization) && needsAuth != nil {
					needsAuth.Store(true)
				}
				return nil, err
			}
			h := http.Header{}
			h.Set("Authorization", "Bearer "+tok)
			return h, nil
		}
	}
	return nil
}

type CatalogGroup struct {
	ID       string        `json:"id"`
	Kind     string        `json:"kind"`
	Slug     string        `json:"slug"`
	Name     string        `json:"name"`
	Template *string       `json:"template"`
	IconURL  *string       `json:"iconUrl"`
	Auth     string        `json:"auth"`
	Enabled  bool          `json:"enabled"`
	Status   string        `json:"status"`
	Tools    []CatalogTool `json:"tools"`
}

type CatalogTool struct {
	Name        string `json:"name"`
	Label       string `json:"label"`
	Description string `json:"description"`
	Confirm     bool   `json:"confirm"`
	ReadOnly    bool   `json:"readOnly"`
}

func (s *Service) Catalog(ctx context.Context, tenantID string) ([]CatalogGroup, error) {
	rows, err := s.q.TenantConnectorTools(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	out := []CatalogGroup{}
	index := map[string]int{}
	for _, t := range rows {
		if !t.Enabled || t.RemovedAt != nil {
			continue
		}
		i, ok := index[t.ConnectorID]
		if !ok {
			i = len(out)
			index[t.ConnectorID] = i
			out = append(out, CatalogGroup{ID: t.ConnectorID, Kind: t.Kind, Slug: t.Slug, Name: t.ConnectorName, Template: t.Template, IconURL: t.IconUrl, Auth: t.Auth, Enabled: t.ConnectorEnabled, Status: t.Status})
		}
		desc := t.Description
		if desc == "" {
			desc = t.Title
		}
		out[i].Tools = append(out[i].Tools, CatalogTool{Name: t.Key, Label: t.Label, Description: cutRunes(desc, 160), Confirm: t.Confirm, ReadOnly: t.ReadOnly})
	}
	return out, nil
}

// Labels are the names people see for connector tools (also removed ones, for history): 连接器 · 工具.
func (s *Service) Labels(ctx context.Context, tenantID string) map[string]string {
	out := map[string]string{}
	rows, err := s.q.TenantConnectorTools(ctx, tenantID)
	if err != nil {
		slog.Warn("connector labels", "err", err)
		return out
	}
	for _, t := range rows {
		out[t.Key] = t.ConnectorName + " · " + t.Label
	}
	return out
}

// Descs are the tool descriptions (kind, summary argument) of connector and pack tools, by the name the model sees.
func (s *Service) Descs(ctx context.Context, tenantID string) map[string]tooldesc.Desc {
	out := map[string]tooldesc.Desc{}
	rows, err := s.q.TenantConnectorTools(ctx, tenantID)
	if err != nil {
		slog.Warn("connector tool descriptions", "err", err)
		return out
	}
	for _, t := range rows {
		out[t.Key] = tooldesc.Parse(t.Meta)
	}
	return out
}

func (s *Service) Known(ctx context.Context, tenantID string) (map[string]bool, error) {
	rows, err := s.q.TenantConnectorTools(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, t := range rows {
		if t.RemovedAt == nil {
			out[t.Key] = true
		}
	}
	return out, nil
}

func (s *Service) Departments(ctx context.Context) ([]feishu.Department, error) {
	app := s.feishu.FirstApp()
	if app == nil {
		return nil, apperr.Invalidf("还没有接入飞书")
	}
	d, err := s.feishu.Departments(ctx, app.AppID)
	if err != nil {
		return nil, apperr.Invalidf("读取飞书部门失败：请在飞书开放平台给应用开通通讯录的部门权限，并把通讯录权限范围设为全部成员（%s）", err.Error())
	}
	return d, nil
}

func (s *Service) allowed(ctx context.Context, c *query.Connector, p Person) bool {
	a := parseAccess(c.Access)
	if a.All {
		return true
	}
	for _, u := range a.Users {
		if u == p.UserID {
			return true
		}
	}
	if len(a.Departments) == 0 || p.FeishuAppID == "" || p.FeishuOpenID == "" {
		return false
	}
	mine, err := s.feishu.UserDepartments(ctx, p.FeishuAppID, p.FeishuOpenID)
	if err != nil {
		slog.Warn("user departments", "user", p.UserID, "err", err)
		return false
	}
	parent := map[string]string{}
	if tree, err := s.feishu.Departments(ctx, p.FeishuAppID); err == nil {
		for _, d := range tree {
			parent[d.ID] = d.ParentID
		}
	}
	want := map[string]bool{}
	for _, d := range a.Departments {
		want[d.ID] = true
	}
	for _, d := range mine {
		// A rule on a department covers its sub-departments.
		for i := 0; d != "" && d != "0" && i < 50; i++ {
			if want[d] {
				return true
			}
			d = parent[d]
		}
	}
	return false
}

type Grant struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Description string     `json:"description"`
	CreatedAt   time.Time  `json:"createdAt"`
	UpdatedAt   time.Time  `json:"updatedAt"`
	ExpiresAt   *time.Time `json:"expiresAt"`
}

func (s *Service) Grants(ctx context.Context, userID string) ([]Grant, error) {
	rows, err := s.q.UserConnectorGrants(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]Grant, len(rows))
	for i, r := range rows {
		out[i] = Grant{ID: r.ID, Name: r.Name, Description: r.Description, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, ExpiresAt: r.ExpiresAt}
	}
	return out, nil
}

func (s *Service) Revoke(ctx context.Context, userID, connectorID string) error {
	n, err := s.q.DeleteConnectorToken(ctx, query.DeleteConnectorTokenParams{ConnectorID: connectorID, UserID: userID})
	if err == nil && n == 0 {
		return apperr.ErrNotFound
	}
	return err
}
