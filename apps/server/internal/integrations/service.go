package integrations

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"orvia/internal/feishu"
	"orvia/internal/platform/apperr"
	"orvia/internal/platform/crypto"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
	"orvia/internal/platform/httpx"
	"orvia/internal/platform/notify"
)

type Service struct {
	pool      *db.Pool
	q         *query.Queries
	feishu    *feishu.Service
	box       *crypto.Box
	notify    notify.Notifier
	publicURL string
}

func New(pool *db.Pool, f *feishu.Service, box *crypto.Box, n notify.Notifier, publicURL string) *Service {
	return &Service{pool: pool, q: query.New(pool), feishu: f, box: box, notify: n, publicURL: publicURL}
}

func (h *Service) List(ctx context.Context) (map[string]any, error) {
	detail, err := h.Feishu(ctx)
	if err != nil {
		return nil, err
	}
	platforms := make([]map[string]any, len(Platforms))
	for i, p := range Platforms {
		m := map[string]any{"id": p.ID, "name": p.Name, "description": p.Description, "available": p.Available, "status": "unavailable", "bot": nil, "stats": nil}
		if p.ID == "feishu" {
			m["status"] = "not_configured"
			if detail.Configured {
				m["status"], m["bot"], m["stats"] = overall(detail.Checks), detail.Bot, detail.Stats
			}
		}
		platforms[i] = m
	}
	return map[string]any{"platforms": platforms, "web": map[string]string{"url": h.publicURL}}, nil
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
	// Pack 为飞书内置工具包对应的连接器摘要（{id, enabled}；接入飞书前 id 为 null）。
	Pack map[string]any `json:"pack"`
}

type agentRow struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Tools []string `json:"tools"`
}

func (h *Service) Feishu(ctx context.Context) (*Detail, error) {
	app, err := h.q.FeishuApp(ctx)
	configured := !db.NoRows(err)
	if err != nil && configured {
		return nil, err
	}
	rows, err := h.q.Agents(ctx)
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
	enabled, err := h.q.EnabledPackTools(ctx, feishu.PackKind)
	if err != nil {
		return nil, err
	}
	pack := map[string]any{"id": nil, "enabled": false}
	if pc, err := h.q.PackConnector(ctx, feishu.PackKind); err == nil {
		pack = map[string]any{"id": pc.ID, "enabled": pc.Enabled}
	} else {
		// 工具包尚未创建时默认视为全部工具开启，与首次同步后的初始状态保持一致。
		for _, t := range feishu.Pack {
			enabled = append(enabled, t.Name)
		}
	}
	scopes := feishu.ScopesFor(enabled)
	userScopes := make([]Scope, len(scopes))
	for i, sc := range scopes {
		userScopes[i] = Scope{Scope: sc, Label: feishu.ScopeLabels[sc], Required: true}
	}
	setup := map[string]any{"redirectUrl": h.publicURL + "/api/feishu/oauth/callback", "appScopes": AppScopes, "userScopes": userScopes, "events": Events}
	if !configured {
		return &Detail{Configured: false, Checks: []check{}, Skills: skills(agents, enabled, nil), Setup: setup, Agents: agentList, Pack: pack}, nil
	}

	bot, probeErr := h.feishu.Bot(ctx)
	conn, lastEvent, err := feishu.ReadStatus(ctx, h.q, app.AppID)
	if err != nil {
		return nil, err
	}
	st, err := h.q.FeishuStats(ctx)
	if err != nil {
		return nil, err
	}
	stats := map[string]any{"authorized": st.Authorized, "linked": st.Linked, "runs7d": st.Runs7d, "people7d": st.People7d, "groups": nil}
	if app.Enabled && bot != nil {
		stats["groups"] = len(h.feishu.BotChats(ctx))
	}
	usages, err := h.q.ToolStats(ctx, 30)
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
		checks = append(checks, check{"credentials", "应用凭证", "error", explain(probeErr)})
	}
	if !app.Enabled {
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
	checks = append(checks, check{
		"scopes", "员工授权范围", "ok",
		fmt.Sprintf("按开启的飞书工具申请 %d 项权限。开放平台里要开通「接入指南」第 3 步列出的用户身份权限", len(scopes)),
	})

	return &Detail{
		Configured: true,
		Config: map[string]any{
			"appId": app.AppID, "edition": app.Edition, "agentId": app.AgentID,
			"enabled": app.Enabled, "updatedAt": httpx.Time{Time: app.UpdatedAt},
		},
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
			ts = append(ts, map[string]any{
				"name": t.Name, "label": t.Label, "description": t.Description, "identity": identity, "sideEffect": t.Confirms,
				"userScopes": t.Scopes, "on": slices.Contains(enabled, t.Name), "agents": as, "calls": usage[t.Name][0], "errors": usage[t.Name][1],
			})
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

// seal 把表单转成要保存的配置，没填的部分留空。
func (h *Service) seal(in ConfigInput) query.SaveFeishuAppParams {
	p := query.SaveFeishuAppParams{AppID: strings.TrimSpace(in.AppID), Edition: in.Edition, AgentID: in.AgentID, Enabled: in.Enabled}
	if secret := strings.TrimSpace(in.AppSecret); secret != "" {
		p.Secret = h.box.Encrypt(secret)
	}
	return p
}

// fill 用已接入的应用 cur 补全留空的部分；还没接入时 cur 是零值。密钥属于原来的应用，换了 App ID 就不沿用。
func fill(p query.SaveFeishuAppParams, cur query.FeishuApp) query.SaveFeishuAppParams {
	p.AppID = cmp.Or(p.AppID, cur.AppID)
	p.Edition = cmp.Or(p.Edition, cur.Edition, feishu.EditionFeishu)
	p.AgentID = cmp.Or(p.AgentID, cur.AgentID)
	if p.AppID == cur.AppID {
		p.Secret = cmp.Or(p.Secret, cur.Secret)
	}
	return p
}

type credentials struct{ appID, secret, edition string }

// Test 仅校验飞书应用凭证而不落库。
func (h *Service) Test(ctx context.Context, in ConfigInput) (*TestResult, error) {
	cur, err := h.q.FeishuApp(ctx)
	if err != nil && !db.NoRows(err) {
		return nil, err
	}
	return h.test(ctx, fill(h.seal(in), cur))
}

func (h *Service) test(ctx context.Context, app query.SaveFeishuAppParams) (*TestResult, error) {
	if app.AppID == "" {
		return nil, apperr.Invalidf("请填写 App ID")
	}
	if app.Secret == "" {
		return nil, apperr.Invalidf("请填写 App Secret")
	}
	secret, err := h.box.Decrypt(app.Secret)
	if err != nil {
		return nil, err
	}
	bot, err := feishu.Probe(ctx, app.AppID, secret, app.Edition)
	if err != nil {
		return &TestResult{OK: false, Error: explain(err)}, nil
	}
	return &TestResult{OK: true, Bot: bot}, nil
}

var appIDPattern = regexp.MustCompile(`(?i)^cli_[a-z0-9]+$`)

// Save 创建或更新飞书应用配置；保存前先校验凭证有效性，保存后广播通知各进程重载。
func (h *Service) Save(ctx context.Context, in ConfigInput) (*Detail, error) {
	cur, err := h.q.FeishuApp(ctx)
	if err != nil && !db.NoRows(err) {
		return nil, err
	}
	form := h.seal(in)
	next := fill(form, cur)
	if !appIDPattern.MatchString(next.AppID) {
		return nil, apperr.Invalidf("App ID 的格式不对，应该以 cli_ 开头")
	}
	if next.AgentID == "" {
		return nil, apperr.Invalidf("请选择由哪个智能体回复飞书消息")
	}
	if !httpx.IsUUID(next.AgentID) {
		return nil, apperr.Invalidf("智能体不存在")
	}
	if _, err := h.q.AgentRef(ctx, next.AgentID); db.NoRows(err) {
		return nil, apperr.Invalidf("智能体不存在")
	} else if err != nil {
		return nil, err
	}
	checked := credentials{next.AppID, next.Secret, next.Edition}
	if checked != (credentials{cur.AppID, cur.Secret, cur.Edition}) {
		t, err := h.test(ctx, next)
		if err != nil {
			return nil, err
		}
		if !t.OK {
			return nil, apperr.Invalidf("凭证没有通过检查：%s", t.Error)
		}
	}
	err = db.Tx(ctx, h.pool, func(tx pgx.Tx) error {
		q := query.New(tx)
		// 检查凭据期间，别的管理员可能改了配置：锁住最新的一行，重新补全没填的部分。
		cur, err := q.LockFeishuApp(ctx)
		if err != nil && !db.NoRows(err) {
			return err
		}
		next := fill(form, cur)
		creds := credentials{next.AppID, next.Secret, next.Edition}
		if creds != (credentials{cur.AppID, cur.Secret, cur.Edition}) && creds != checked {
			return apperr.Invalidf("别的管理员刚改了飞书配置，请刷新页面后再保存")
		}
		if err := q.SaveFeishuApp(ctx, next); err != nil {
			return err
		}
		if next.AppID != cur.AppID {
			// 成员的令牌是旧应用发的，新应用用不了。
			if err := q.DeleteAllFeishuTokens(ctx); err != nil {
				return err
			}
		}
		return h.notify.Publish(ctx, tx, notify.FeishuApp, notify.Resync)
	})
	if err != nil {
		return nil, err
	}
	if err := h.feishu.Reload(ctx); err != nil {
		return nil, err
	}
	return h.Feishu(ctx)
}
