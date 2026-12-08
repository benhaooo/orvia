package integrations

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"orvia/internal/feishu"
	"orvia/internal/platform/apperr"
	"orvia/internal/platform/config"
	"orvia/internal/platform/crypto"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
	"orvia/internal/platform/httpx"
	"orvia/internal/platform/notify"
)

type Service struct {
	pool   *db.Pool
	q      *query.Queries
	feishu *feishu.Service
	box    *crypto.Box
	notify notify.Notifier
	config *config.Config

	mu     sync.Mutex
	probes map[string]probe
}

func New(pool *db.Pool, f *feishu.Service, box *crypto.Box, n notify.Notifier, cfg *config.Config) *Service {
	return &Service{pool: pool, q: query.New(pool), feishu: f, box: box, notify: n, config: cfg, probes: map[string]probe{}}
}

type probe struct {
	at  time.Time
	bot *feishu.Bot
	err string
}

const probeTTL = time.Minute

type channel struct {
	query.Channel
	Settings feishu.ChannelSettings
}

func (h *Service) channel(ctx context.Context, tenantID string) (*channel, error) {
	row, err := h.q.TenantFeishuChannel(ctx, tenantID)
	if db.NoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	c := &channel{Channel: row}
	_ = json.Unmarshal(row.Settings, &c.Settings)
	return c, nil
}

func (h *Service) edition(c *channel) string {
	if c != nil && c.Settings.Edition != "" {
		return c.Settings.Edition
	}
	return h.config.Edition()
}

func (h *Service) List(ctx context.Context, tenantID string) (map[string]any, error) {
	ch, err := h.channel(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	var detail *Detail
	if ch != nil {
		if detail, err = h.Feishu(ctx, tenantID); err != nil {
			return nil, err
		}
	}
	platforms := make([]map[string]any, len(Platforms))
	for i, p := range Platforms {
		m := map[string]any{"id": p.ID, "name": p.Name, "description": p.Description, "available": p.Available, "status": "unavailable", "bot": nil, "stats": nil}
		if p.ID == "feishu" {
			m["status"] = "not_configured"
			if detail != nil {
				m["status"], m["bot"], m["stats"] = overall(detail.Checks), detail.Bot, detail.Stats
			}
		}
		platforms[i] = m
	}
	return map[string]any{"platforms": platforms, "web": map[string]string{"url": h.config.PublicURL}}, nil
}

type check struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	State  string `json:"state"`
	Detail string `json:"detail"`
}

type Detail struct {
	Configured bool             `json:"configured"`
	Config     any              `json:"config"`
	Bot        *feishu.Bot      `json:"bot"`
	Checks     []check          `json:"checks"`
	Stats      any              `json:"stats"`
	Skills     []map[string]any `json:"skills"`
	Setup      map[string]any   `json:"setup"`
	Agents     []map[string]any `json:"agents"`
	// Pack is the Feishu tool pack's connector ({id, enabled}; id is null before Feishu is connected).
	Pack map[string]any `json:"pack"`
}

type agentRow struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Tools []string `json:"tools"`
}

func (h *Service) Feishu(ctx context.Context, tenantID string) (*Detail, error) {
	ch, err := h.channel(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	rows, err := h.q.Agents(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	agents := make([]agentRow, len(rows))
	for i, a := range rows {
		agents[i] = agentRow{ID: a.ID, Name: a.Name}
		_ = json.Unmarshal(a.Tools, &agents[i].Tools)
	}
	agentList := make([]map[string]any, len(agents))
	for i, a := range agents {
		agentList[i] = map[string]any{"id": a.ID, "name": a.Name}
	}
	enabled, err := h.q.EnabledPackTools(ctx, query.EnabledPackToolsParams{TenantID: tenantID, Kind: feishu.PackKind})
	if err != nil {
		return nil, err
	}
	pack := map[string]any{"id": nil, "enabled": false}
	if pc, err := h.q.PackConnector(ctx, query.PackConnectorParams{TenantID: tenantID, Kind: feishu.PackKind}); err == nil {
		pack = map[string]any{"id": pc.ID, "enabled": pc.Enabled}
	} else {
		// Before the pack exists every tool counts as on: that is how it starts.
		for _, t := range feishu.Pack {
			enabled = append(enabled, t.Name)
		}
	}
	scopes := feishu.ScopesFor(enabled)
	userScopes := make([]Scope, len(scopes))
	for i, sc := range scopes {
		userScopes[i] = Scope{Scope: sc, Label: feishu.ScopeLabels[sc], Required: true}
	}
	setup := map[string]any{"redirectUrl": h.config.PublicURL + "/api/feishu/oauth/callback", "appScopes": AppScopes, "userScopes": userScopes, "events": Events}
	if ch == nil {
		return &Detail{Configured: false, Checks: []check{}, Skills: skills(agents, enabled, nil), Setup: setup, Agents: agentList, Pack: pack}, nil
	}

	hasSecret := ch.Secret != nil || ch.AppID == h.config.Feishu.AppID
	var bot *feishu.Bot
	probeErr := "还没有填写 App Secret"
	if hasSecret {
		bot, probeErr = h.cachedProbe(ctx, ch.AppID)
	}
	conn, lastEvent, err := feishu.ReadStatus(ctx, h.q, ch.AppID)
	if err != nil {
		return nil, err
	}
	st, err := h.q.FeishuStats(ctx, query.FeishuStatsParams{AppID: ch.AppID, TenantID: tenantID})
	if err != nil {
		return nil, err
	}
	stats := map[string]any{"authorized": st.Authorized, "linked": st.Linked, "runs7d": st.Runs7d, "people7d": st.People7d, "groups": nil}
	if ch.Enabled && bot != nil {
		if _, err := h.feishu.Client(ch.AppID); err == nil {
			stats["groups"] = len(h.feishu.BotChats(ctx, ch.AppID))
		}
	}
	usages, err := h.q.ToolStats(ctx, query.ToolStatsParams{TenantID: tenantID, Days: 30})
	if err != nil {
		return nil, err
	}
	byTool := map[string][2]int{}
	for _, x := range usages {
		byTool[x.Tool] = [2]int{int(x.Calls), int(x.Errors)}
	}
	sk := skills(agents, enabled, byTool)

	checks := []check{}
	if bot != nil {
		checks = append(checks, check{"credentials", "应用凭证", "ok", "已连接机器人「" + bot.Name + "」"})
	} else {
		checks = append(checks, check{"credentials", "应用凭证", "error", probeErr})
	}
	if !ch.Enabled {
		checks = append(checks, check{"connection", "长连接", "off", "接入已停用"})
	} else {
		checks = append(checks, connectionCheck(conn))
	}
	if lastEvent == nil {
		checks = append(checks, check{"events", "事件订阅", "warn", "还没收到过飞书事件。确认开放平台里用长连接订阅了「接收消息」，然后给机器人发一条消息试试"})
	} else {
		t := lastEvent.In(shanghai)
		checks = append(checks, check{"events", "事件订阅", "ok", fmt.Sprintf("最近一次收到事件：%d/%d/%d %02d:%02d:%02d", t.Year(), int(t.Month()), t.Day(), t.Hour(), t.Minute(), t.Second())})
	}
	checks = append(checks, check{"scopes", "员工授权范围", "ok",
		fmt.Sprintf("按开启的飞书工具申请 %d 项权限。开放平台里要开通「接入指南」第 3 步列出的用户身份权限", len(scopes))})

	return &Detail{
		Configured: true,
		Config: map[string]any{"appId": ch.AppID, "hasSecret": hasSecret, "edition": h.edition(ch), "agentId": ch.AgentID,
			"enabled": ch.Enabled, "updatedAt": httpx.Time{Time: ch.UpdatedAt}},
		Bot: bot, Checks: checks, Stats: stats, Skills: sk, Setup: setup, Agents: agentList, Pack: pack,
	}, nil
}

var shanghai = func() *time.Location {
	if loc, err := time.LoadLocation("Asia/Shanghai"); err == nil {
		return loc
	}
	return time.FixedZone("CST", 8*3600)
}()

func skills(agents []agentRow, enabled []string, usage map[string][2]int) []map[string]any {
	out := make([]map[string]any, len(Skills))
	for i, g := range Skills {
		ts := []map[string]any{}
		for _, name := range g.Tools {
			t := feishu.PackToolByName(name)
			if t == nil {
				continue
			}
			as := make([]map[string]any, len(agents))
			for k, a := range agents {
				as[k] = map[string]any{"id": a.ID, "name": a.Name, "enabled": slices.Contains(a.Tools, t.Name)}
			}
			identity := "员工本人"
			if t.Name == "send_message" {
				identity = "机器人"
			}
			ts = append(ts, map[string]any{"name": t.Name, "label": t.Label, "description": t.Description, "identity": identity, "sideEffect": t.Confirms,
				"userScopes": t.Scopes, "on": slices.Contains(enabled, t.Name), "agents": as, "calls": usage[t.Name][0], "errors": usage[t.Name][1]})
		}
		out[i] = map[string]any{"id": g.ID, "name": g.Name, "description": g.Description, "tools": ts}
	}
	return out
}

func connectionCheck(c *feishu.ConnectionStatus) check {
	if c == nil {
		return check{"connection", "长连接", "error", "没有服务在连接。确认接入层（ROLE=gateway 或 all）在运行"}
	}
	switch c.State {
	case "connected":
		return check{"connection", "长连接", "ok", "已连接，实时接收飞书消息"}
	case "connecting":
		return check{"connection", "长连接", "warn", "正在连接…"}
	case "reconnecting":
		return check{"connection", "长连接", "warn", "连接断开，正在重连…"}
	case "failed":
		d := "连接失败"
		if c.Error != "" {
			d += "：" + c.Error
		}
		return check{"connection", "长连接", "error", d}
	}
	return check{"connection", "长连接", "off", "未连接"}
}

func overall(checks []check) string {
	for _, c := range checks {
		if c.ID == "connection" && c.State == "off" {
			return "off"
		}
	}
	for _, c := range checks {
		if c.State == "error" {
			return "error"
		}
	}
	for _, c := range checks {
		if c.State == "warn" {
			return "attention"
		}
	}
	return "connected"
}

func explain(err error) string {
	m := err.Error()
	switch {
	case regexp.MustCompile(`(?i)10003|10014|99991663|99991664|invalid app_secret|app secret invalid`).MatchString(m):
		return "App ID 或 App Secret 不对"
	case regexp.MustCompile(`(?i)99991672|access denied`).MatchString(m):
		return "应用缺少权限，请在开放平台开通后发布新版本"
	case regexp.MustCompile(`(?i)no such host|connection refused|timeout|dial tcp`).MatchString(m):
		return "连不上飞书开放平台，检查服务器网络"
	}
	return m
}

func (h *Service) cachedProbe(ctx context.Context, appID string) (*feishu.Bot, string) {
	h.mu.Lock()
	hit, ok := h.probes[appID]
	h.mu.Unlock()
	if ok && time.Since(hit.at) < probeTTL {
		return hit.bot, hit.err
	}
	var p probe
	app, err := h.feishu.App(appID)
	if err == nil {
		p.bot, err = feishu.Probe(ctx, app.AppID, app.AppSecret, app.Edition)
	}
	if err != nil {
		p.err = explain(err)
	}
	p.at = time.Now()
	h.mu.Lock()
	h.probes[appID] = p
	h.mu.Unlock()
	return p.bot, p.err
}

type ConfigInput struct {
	AppID     string `json:"appId"`
	AppSecret string `json:"appSecret"`
	Edition   string `json:"edition"`
	AgentID   string `json:"agentId"`
	Enabled   *bool  `json:"enabled"`
}

type TestResult struct {
	OK    bool        `json:"ok"`
	Bot   *feishu.Bot `json:"bot,omitempty"`
	Error string      `json:"error,omitempty"`
}

// Test checks credentials without saving them. A missing secret means "the stored one" for the configured app.
func (h *Service) Test(ctx context.Context, tenantID string, in ConfigInput) (*TestResult, error) {
	ch, err := h.channel(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	appID := strings.TrimSpace(in.AppID)
	if appID == "" && ch != nil {
		appID = ch.AppID
	}
	if appID == "" {
		return nil, apperr.Invalidf("请填写 App ID")
	}
	secret := strings.TrimSpace(in.AppSecret)
	if secret == "" && ch != nil && ch.AppID == appID {
		if app, err := h.feishu.App(appID); err == nil {
			secret = app.AppSecret
		}
	}
	if secret == "" {
		return nil, apperr.Invalidf("请填写 App Secret")
	}
	edition := in.Edition
	if edition == "" {
		edition = h.edition(ch)
	}
	bot, err := feishu.Probe(ctx, appID, secret, edition)
	if err != nil {
		return &TestResult{OK: false, Error: explain(err)}, nil
	}
	return &TestResult{OK: true, Bot: bot}, nil
}

var appIDPattern = regexp.MustCompile(`(?i)^cli_[a-z0-9]+$`)

// Save creates or updates the tenant's Feishu app. Credentials are checked before saving; every process reloads.
func (h *Service) Save(ctx context.Context, tenantID string, in ConfigInput) (*Detail, error) {
	ch, err := h.channel(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	appID := strings.TrimSpace(in.AppID)
	if appID == "" && ch != nil {
		appID = ch.AppID
	}
	if !appIDPattern.MatchString(appID) {
		return nil, apperr.Invalidf("App ID 的格式不对，应该以 cli_ 开头")
	}
	edition := in.Edition
	if edition == "" {
		edition = "feishu"
		if ch != nil && ch.Settings.Edition != "" {
			edition = ch.Settings.Edition
		}
	}
	secret := strings.TrimSpace(in.AppSecret)
	oldEdition := "feishu"
	if ch != nil && ch.Settings.Edition != "" {
		oldEdition = ch.Settings.Edition
	}
	if ch == nil || appID != ch.AppID || secret != "" || edition != oldEdition {
		t, err := h.Test(ctx, tenantID, ConfigInput{AppID: appID, AppSecret: secret, Edition: edition})
		if err != nil {
			return nil, err
		}
		if !t.OK {
			return nil, apperr.Invalidf("凭证没有通过检查：%s", t.Error)
		}
	}
	settings := feishu.ChannelSettings{Edition: edition}

	agentID := in.AgentID
	if agentID == "" && ch != nil {
		agentID = ch.AgentID
	}
	if agentID != "" {
		found := false
		if httpx.IsUUID(agentID) {
			_, err := h.q.TenantAgent(ctx, query.TenantAgentParams{ID: agentID, TenantID: tenantID})
			found = err == nil
		}
		if !found {
			return nil, apperr.Invalidf("智能体不存在")
		}
	} else {
		first, err := h.q.FirstAgent(ctx, tenantID)
		if err != nil {
			return nil, err
		}
		agentID = first.ID
	}

	var sealed *string
	if secret != "" {
		s := h.box.Encrypt(secret)
		sealed = &s
	}
	rawSettings, _ := json.Marshal(settings)
	if ch != nil {
		err = h.q.UpdateFeishuChannel(ctx, query.UpdateFeishuChannelParams{ID: ch.ID, AppID: appID, Settings: rawSettings, AgentID: agentID,
			Secret: sealed, Enabled: in.Enabled})
	} else {
		enabled := true
		if in.Enabled != nil {
			enabled = *in.Enabled
		}
		err = h.q.CreateChannel(ctx, query.CreateChannelParams{TenantID: tenantID, Type: "feishu", Name: "飞书机器人", AppID: appID,
			Secret: sealed, Settings: rawSettings, AgentID: agentID, Enabled: enabled})
	}
	if db.UniqueViolation(err) {
		return nil, apperr.Invalidf("这个飞书应用已经被接入了")
	}
	if err != nil {
		return nil, err
	}
	h.mu.Lock()
	delete(h.probes, appID)
	h.mu.Unlock()
	if err := h.notify.Publish(ctx, h.pool, notify.Channels, "feishu"); err != nil {
		return nil, err
	}
	if err := h.feishu.Reload(ctx); err != nil {
		return nil, err
	}
	return h.Feishu(ctx, tenantID)
}
