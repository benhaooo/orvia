// Package admin is the admin console API (/api/admin/…): usage, agents, the audit log, members.
package admin

import (
	"context"
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"

	"orvia/internal/agent"
	"orvia/internal/connectors"
	"orvia/internal/persona"
	"orvia/internal/platform/apperr"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
	"orvia/internal/sandbox"
	"orvia/internal/tools"
)

type Service struct {
	q          *query.Queries
	connectors *connectors.Service
	// defaultModel is the deployment's model, used by agents that don't name one.
	defaultModel agent.ModelConfig
}

func New(pool *db.Pool, cs *connectors.Service, defaultModel agent.ModelConfig) *Service {
	return &Service{q: query.New(pool), connectors: cs, defaultModel: defaultModel}
}

// label is a tool's name for people: built-in tools by name, connector tools as 连接器 · 工具.
func (s *Service) label(ctx context.Context, tenantID string) func(string) string {
	labels := s.connectors.Labels(ctx, tenantID)
	return func(name string) string {
		if l, ok := labels[name]; ok {
			return l
		}
		if l, ok := sandbox.Labels[name]; ok {
			return l
		}
		return tools.Label(name)
	}
}

// ToolCatalog is what the agent editor offers: built-in tools, and each connector's enabled tools.
type ToolCatalog struct {
	Builtin    []tools.Info              `json:"builtin"`
	Connectors []connectors.CatalogGroup `json:"connectors"`
	// DefaultModel is what agents without a model of their own use.
	DefaultModel agent.ModelConfig `json:"defaultModel"`
}

func (s *Service) Tools(ctx context.Context, tenantID string) (*ToolCatalog, error) {
	groups, err := s.connectors.Catalog(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	return &ToolCatalog{Builtin: tools.Catalog, Connectors: groups, DefaultModel: s.defaultModel}, nil
}

// ToolStat is a tool's call count with its label.
type ToolStat struct {
	query.ToolStatsRow
	Label string `json:"label"`
}

// ToolStats are calls per tool over the last days.
func (s *Service) ToolStats(ctx context.Context, tenantID string, days int) ([]ToolStat, error) {
	rows, err := s.q.ToolStats(ctx, query.ToolStatsParams{TenantID: tenantID, Days: int32(days)})
	if err != nil {
		return nil, err
	}
	label := s.label(ctx, tenantID)
	out := make([]ToolStat, len(rows))
	for i, r := range rows {
		out[i] = ToolStat{r, label(r.Tool)}
	}
	return out, nil
}

// Overview is usage over the last days: totals, per day, per agent / person / tool / entry point.
type Overview struct {
	Days   int `json:"days"`
	Totals struct {
		query.OverviewTotalsRow
		ToolCalls  int32 `json:"toolCalls"`
		ToolErrors int32 `json:"toolErrors"`
	} `json:"totals"`
	Daily       json.RawMessage `json:"daily"`
	ByAgent     json.RawMessage `json:"byAgent"`
	ByUser      json.RawMessage `json:"byUser"`
	ByTool      []ToolStat      `json:"byTool"`
	BySource    json.RawMessage `json:"bySource"`
	ByConnector json.RawMessage `json:"byConnector"`
}

func (s *Service) Overview(ctx context.Context, tenantID string, days int) (*Overview, error) {
	o := &Overview{Days: days}
	totals, err := s.q.OverviewTotals(ctx, query.OverviewTotalsParams{TenantID: tenantID, Days: int32(days)})
	if err != nil {
		return nil, err
	}
	toolTotals, err := s.q.OverviewToolTotals(ctx, query.OverviewToolTotalsParams{TenantID: tenantID, Days: int32(days)})
	if err != nil {
		return nil, err
	}
	o.Totals.OverviewTotalsRow, o.Totals.ToolCalls, o.Totals.ToolErrors = totals, toolTotals.Calls, toolTotals.Errors
	if o.Daily, err = s.q.OverviewDaily(ctx, query.OverviewDailyParams{TenantID: tenantID, Days: int32(days)}); err != nil {
		return nil, err
	}
	if o.ByAgent, err = s.q.OverviewByAgent(ctx, query.OverviewByAgentParams{TenantID: tenantID, Days: int32(days)}); err != nil {
		return nil, err
	}
	if o.ByUser, err = s.q.OverviewByUser(ctx, query.OverviewByUserParams{TenantID: tenantID, Days: int32(days)}); err != nil {
		return nil, err
	}
	if o.ByTool, err = s.ToolStats(ctx, tenantID, days); err != nil {
		return nil, err
	}
	if o.BySource, err = s.q.OverviewBySource(ctx, query.OverviewBySourceParams{TenantID: tenantID, Days: int32(days)}); err != nil {
		return nil, err
	}
	if o.ByConnector, err = s.q.OverviewConnectors(ctx, query.OverviewConnectorsParams{TenantID: tenantID, Days: int32(days)}); err != nil {
		return nil, err
	}
	return o, nil
}

func (s *Service) Agents(ctx context.Context, tenantID string) ([]query.Agent, error) {
	return s.q.Agents(ctx, tenantID)
}

// AgentInput is a create or a partial update; absent fields stay as they are.
type AgentInput struct {
	Name         *string         `json:"name"`
	Description  *string         `json:"description"`
	SystemPrompt *string         `json:"systemPrompt"`
	Tools        *[]string       `json:"tools"`
	Model        json.RawMessage `json:"model"`
	// Skills the agent may use; null = every enabled skill.
	Skills json.RawMessage `json:"skills"`
	// Computer is the agent's own sandbox spec and network; null = the defaults.
	Computer json.RawMessage `json:"computer"`
	// MaxTurns is how many model calls one reply may make.
	MaxTurns *int32 `json:"maxTurns"`
	// Persona is how the agent looks; a new agent without one gets the first look no other agent wears.
	Persona json.RawMessage `json:"persona"`
}

type agentValues struct {
	name, description, systemPrompt *string
	tools                           json.RawMessage
	setModel                        bool
	model                           json.RawMessage
	setSkills                       bool
	skills                          json.RawMessage
	setComputer                     bool
	computer                        json.RawMessage
	maxTurns                        *int32
	persona                         json.RawMessage
}

func validateAgent(b AgentInput, creating bool, connectorTools map[string]bool) (*agentValues, error) {
	v := &agentValues{}
	if b.Name != nil || creating {
		name := ""
		if b.Name != nil {
			name = strings.TrimSpace(*b.Name)
		}
		if name == "" || utf8.RuneCountInString(name) > 40 {
			return nil, apperr.Invalidf("名称必填，最多 40 个字")
		}
		v.name = &name
	}
	if b.Description != nil {
		d := []rune(*b.Description)
		desc := string(d[:min(len(d), 200)])
		v.description = &desc
	}
	if b.SystemPrompt != nil || creating {
		p := ""
		if b.SystemPrompt != nil {
			p = strings.TrimSpace(*b.SystemPrompt)
		}
		if p == "" {
			return nil, apperr.Invalidf("提示词必填")
		}
		if utf8.RuneCountInString(p) > 20_000 {
			return nil, apperr.Invalidf("提示词太长了")
		}
		v.systemPrompt = &p
	}
	if b.Tools != nil {
		seen := map[string]bool{}
		list := []string{}
		for _, t := range *b.Tools {
			if !tools.Known(t) && !connectorTools[t] {
				return nil, apperr.Invalidf("未知的工具")
			}
			if !seen[t] {
				seen[t] = true
				list = append(list, t)
			}
		}
		v.tools, _ = json.Marshal(list)
	}
	if b.MaxTurns != nil {
		if *b.MaxTurns < 5 || *b.MaxTurns > 200 {
			return nil, apperr.Invalidf("最多步数要在 5 到 200 之间")
		}
		v.maxTurns = b.MaxTurns
	}
	if len(b.Persona) > 0 && string(b.Persona) != "null" {
		p, ok := persona.Parse(b.Persona)
		if !ok {
			return nil, apperr.Invalidf("形象不正确")
		}
		v.persona, _ = json.Marshal(p)
	}
	if len(b.Model) > 0 {
		v.setModel = true
		if string(b.Model) != "null" {
			var m agent.ModelConfig
			if json.Unmarshal(b.Model, &m) != nil || strings.TrimSpace(m.Model) == "" || !agent.ValidAPI(m.API) {
				return nil, apperr.Invalidf("模型配置不正确")
			}
			if m.ContextWindow != 0 && (m.ContextWindow < 8000 || m.ContextWindow > 10_000_000) {
				return nil, apperr.Invalidf("上下文窗口要在 8000 到 10000000 之间")
			}
			if m.CompactLimit != 0 && (m.CompactLimit < 8000 || m.CompactLimit > 10_000_000) {
				return nil, apperr.Invalidf("整理上限要在 8000 到 10000000 之间")
			}
			v.model, _ = json.Marshal(m)
		}
	}
	if len(b.Skills) > 0 {
		v.setSkills = true
		if string(b.Skills) != "null" {
			var list []string
			if json.Unmarshal(b.Skills, &list) != nil || len(list) > 200 {
				return nil, apperr.Invalidf("技能配置不正确")
			}
			v.skills, _ = json.Marshal(list)
		}
	}
	if len(b.Computer) > 0 {
		v.setComputer = true
		if string(b.Computer) != "null" {
			var c sandbox.Computer
			if json.Unmarshal(b.Computer, &c) != nil {
				return nil, apperr.Invalidf("电脑配置不正确")
			}
			if err := c.Clean(); err != nil {
				return nil, err
			}
			if c.Spec != "" || c.Network != "" {
				v.computer, _ = json.Marshal(c)
			}
		}
	}
	return v, nil
}

func (s *Service) CreateAgent(ctx context.Context, tenantID string, in AgentInput) (*query.Agent, error) {
	known, err := s.connectors.Known(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	v, err := validateAgent(in, true, known)
	if err != nil {
		return nil, err
	}
	desc := ""
	if v.description != nil {
		desc = *v.description
	}
	if v.tools == nil {
		v.tools = json.RawMessage("[]")
	}
	maxTurns := int32(agent.DefaultMaxTurns)
	if v.maxTurns != nil {
		maxTurns = *v.maxTurns
	}
	if v.persona == nil {
		if v.persona, err = s.nextPersona(ctx, tenantID); err != nil {
			return nil, err
		}
	}
	a, err := s.q.CreateAgent(ctx, query.CreateAgentParams{TenantID: tenantID, Name: *v.name, Description: desc, SystemPrompt: *v.systemPrompt,
		Tools: v.tools, Model: v.model, Skills: v.skills, Computer: v.computer, MaxTurns: maxTurns, Persona: v.persona})
	return &a, err
}

// nextPersona is the look for a new agent: one the tenant's other agents don't wear yet.
func (s *Service) nextPersona(ctx context.Context, tenantID string) (json.RawMessage, error) {
	agents, err := s.q.Agents(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	used := []persona.Persona{}
	for _, a := range agents {
		if p, ok := persona.Parse(a.Persona); ok {
			used = append(used, p)
		}
	}
	return json.Marshal(persona.Next(used))
}

func (s *Service) UpdateAgent(ctx context.Context, tenantID, id string, in AgentInput) (*query.Agent, error) {
	known, err := s.connectors.Known(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	v, err := validateAgent(in, false, known)
	if err != nil {
		return nil, err
	}
	a, err := s.q.UpdateAgent(ctx, query.UpdateAgentParams{ID: id, TenantID: tenantID, Name: v.name, Description: v.description,
		SystemPrompt: v.systemPrompt, Tools: v.tools, MaxTurns: v.maxTurns, Persona: v.persona, SetModel: v.setModel, Model: v.model, SetSkills: v.setSkills, Skills: v.skills,
		SetComputer: v.setComputer, Computer: v.computer})
	if db.NoRows(err) {
		return nil, apperr.ErrNotFound
	}
	return &a, err
}

// AuditFilter narrows the audit log.
type AuditFilter struct {
	Before *time.Time
	Tool   string
	// Connector is a connector's slug: only its tools.
	Connector string
	Limit     int
}

// Audit is every tool call: who started it, with what, and how it went. Newest first, paged by time.
func (s *Service) Audit(ctx context.Context, tenantID string, f AuditFilter) ([]map[string]any, error) {
	p := query.AuditLogParams{TenantID: tenantID, Before: f.Before, RowLimit: int32(f.Limit)}
	if f.Tool != "" {
		p.Tool = &f.Tool
	}
	if f.Connector != "" {
		prefix := f.Connector + "__"
		p.Prefix = &prefix
	}
	raw, err := s.q.AuditLog(ctx, p)
	if err != nil {
		return nil, err
	}
	rows := []map[string]any{}
	if err := json.Unmarshal(raw, &rows); err != nil {
		return nil, err
	}
	label := s.label(ctx, tenantID)
	for _, r := range rows {
		name, _ := r["tool"].(string)
		r["toolLabel"] = label(name)
	}
	return rows, nil
}

// Members are the people of a tenant: role, status, activity, whether they authorized their Feishu identity.
func (s *Service) Members(ctx context.Context, tenantID string) (json.RawMessage, error) {
	return s.q.Members(ctx, tenantID)
}

// UpdateMember changes someone's role or status (not your own).
func (s *Service) UpdateMember(ctx context.Context, tenantID, meID, id string, role, status *string) error {
	if id == meID {
		return apperr.Invalidf("不能修改自己的角色和状态")
	}
	if role != nil && *role != "admin" && *role != "member" {
		return apperr.Invalidf("Bad Request")
	}
	if status != nil && *status != "active" && *status != "disabled" {
		return apperr.Invalidf("Bad Request")
	}
	n, err := s.q.UpdateMember(ctx, query.UpdateMemberParams{ID: id, TenantID: tenantID, Role: role, Status: status})
	if err == nil && n == 0 {
		return apperr.ErrNotFound
	}
	return err
}
