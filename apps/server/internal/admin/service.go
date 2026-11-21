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
	"orvia/internal/platform/apperr"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
	"orvia/internal/tools"
)

type Service struct {
	q          *query.Queries
	connectors *connectors.Service
}

func New(pool *db.Pool, cs *connectors.Service) *Service {
	return &Service{q: query.New(pool), connectors: cs}
}

// label is a tool's name for people: built-in tools by name, connector tools as 连接器 · 工具.
func (s *Service) label(ctx context.Context, tenantID string) func(string) string {
	labels := s.connectors.Labels(ctx, tenantID)
	return func(name string) string {
		if l, ok := labels[name]; ok {
			return l
		}
		return tools.Label(name)
	}
}

// ToolCatalog is what the agent editor offers: built-in tools, and each connector's enabled tools.
type ToolCatalog struct {
	Builtin    []tools.Info              `json:"builtin"`
	Connectors []connectors.CatalogGroup `json:"connectors"`
}

func (s *Service) Tools(ctx context.Context, tenantID string) (*ToolCatalog, error) {
	groups, err := s.connectors.Catalog(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	return &ToolCatalog{Builtin: tools.Catalog, Connectors: groups}, nil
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
}

type agentValues struct {
	name, description, systemPrompt *string
	tools                           json.RawMessage
	setModel                        bool
	model                           json.RawMessage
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
	if len(b.Model) > 0 {
		v.setModel = true
		if string(b.Model) != "null" {
			var m agent.ModelConfig
			if json.Unmarshal(b.Model, &m) != nil || strings.TrimSpace(m.Model) == "" || !agent.ValidAPI(m.API) {
				return nil, apperr.Invalidf("模型配置不正确")
			}
			v.model, _ = json.Marshal(m)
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
	a, err := s.q.CreateAgent(ctx, query.CreateAgentParams{TenantID: tenantID, Name: *v.name, Description: desc, SystemPrompt: *v.systemPrompt,
		Tools: v.tools, Model: v.model})
	return &a, err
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
		SystemPrompt: v.systemPrompt, Tools: v.tools, SetModel: v.setModel, Model: v.model})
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
