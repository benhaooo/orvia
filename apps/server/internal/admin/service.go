package admin

import (
	"cmp"
	"context"
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"

	"orvia/internal/agent"
	"orvia/internal/connectors"
	"orvia/internal/models"
	"orvia/internal/persona"
	"orvia/internal/platform/apperr"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
	"orvia/internal/platform/httpx"
	"orvia/internal/sandbox"
	"orvia/internal/tools"
)

type Service struct {
	pool       *db.Pool
	q          *query.Queries
	connectors *connectors.Service
	models     *models.Service
}

func New(pool *db.Pool, cs *connectors.Service, ms *models.Service) *Service {
	return &Service{pool: pool, q: query.New(pool), connectors: cs, models: ms}
}

// label 将工具标识映射为面向用户的展示名称（通用工具直接取名称，飞书和连接器的工具带上系统名，如「飞书 · 搜索文档」）。
func (s *Service) label(ctx context.Context) func(string) string {
	labels := s.connectors.Labels(ctx)
	return func(name string) string {
		return cmp.Or(labels[name], sandbox.Labels[name], tools.Label(name))
	}
}

type ToolCatalog struct {
	General []tools.Definition `json:"general"`
	// 全部飞书工具，包括关掉的；没有接入飞书时为 null。
	Feishu     []tools.FeishuTool        `json:"feishu"`
	Connectors []connectors.CatalogGroup `json:"connectors"`
}

func (s *Service) Tools(ctx context.Context) (*ToolCatalog, error) {
	groups, err := s.connectors.Catalog(ctx)
	if err != nil {
		return nil, err
	}
	c := &ToolCatalog{General: tools.General, Connectors: groups}
	if _, err := s.q.FeishuApp(ctx); db.NoRows(err) {
		return c, nil
	} else if err != nil {
		return nil, err
	}
	c.Feishu, err = tools.FeishuTools(ctx, s.q)
	return c, err
}

type ToolStat struct {
	query.ToolStatsRow
	Label string `json:"label"`
}

func (s *Service) ToolStats(ctx context.Context, days int) ([]ToolStat, error) {
	rows, err := s.q.ToolStats(ctx, int32(days))
	if err != nil {
		return nil, err
	}
	label := s.label(ctx)
	out := make([]ToolStat, len(rows))
	for i, r := range rows {
		out[i] = ToolStat{r, label(r.Tool)}
	}
	return out, nil
}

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
	ByEntry     json.RawMessage `json:"byEntry"`
	ByConnector json.RawMessage `json:"byConnector"`
}

func (s *Service) Overview(ctx context.Context, days int) (*Overview, error) {
	o := &Overview{Days: days}
	totals, err := s.q.OverviewTotals(ctx, int32(days))
	if err != nil {
		return nil, err
	}
	toolTotals, err := s.q.OverviewToolTotals(ctx, int32(days))
	if err != nil {
		return nil, err
	}
	o.Totals.OverviewTotalsRow, o.Totals.ToolCalls, o.Totals.ToolErrors = totals, toolTotals.Calls, toolTotals.Errors
	if o.Daily, err = s.q.OverviewDaily(ctx, int32(days)); err != nil {
		return nil, err
	}
	if o.ByAgent, err = s.q.OverviewByAgent(ctx, int32(days)); err != nil {
		return nil, err
	}
	if o.ByUser, err = s.q.OverviewByUser(ctx, int32(days)); err != nil {
		return nil, err
	}
	if o.ByTool, err = s.ToolStats(ctx, days); err != nil {
		return nil, err
	}
	if o.ByEntry, err = s.q.OverviewByEntry(ctx, int32(days)); err != nil {
		return nil, err
	}
	if o.ByConnector, err = s.q.OverviewConnectors(ctx, int32(days)); err != nil {
		return nil, err
	}
	return o, nil
}

func (s *Service) Agents(ctx context.Context) ([]query.Agent, error) {
	return s.q.Agents(ctx)
}

// AgentInput 同时用于创建与部分更新；更新时未传入的字段保持原值不变。
type AgentInput struct {
	Name         *string   `json:"name"`
	Description  *string   `json:"description"`
	SystemPrompt *string   `json:"systemPrompt"`
	Tools        *[]string `json:"tools"`
	// 模型 id；null 表示使用默认模型，不传表示不修改。
	ModelID json.RawMessage `json:"modelId"`
	// 允许使用的技能列表；null 表示开放所有已启用的技能。
	Skills json.RawMessage `json:"skills"`
	// 智能体专属的沙箱规格与网络配置；null 表示沿用系统默认配置。
	Computer json.RawMessage `json:"computer"`
	MaxTurns *int32          `json:"maxTurns"`
	// 智能体外观形象；新建时若未指定，则自动分配首个未被其他智能体占用的形象。
	Persona json.RawMessage `json:"persona"`
}

type agentValues struct {
	name, description, systemPrompt *string
	tools                           json.RawMessage
	setModel                        bool
	modelID                         *string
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
			if tools.Find(t) == nil && !connectorTools[t] {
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
	if len(b.ModelID) > 0 {
		v.setModel = true
		if string(b.ModelID) != "null" {
			var id string
			if json.Unmarshal(b.ModelID, &id) != nil || !httpx.IsUUID(id) {
				return nil, apperr.Invalidf("模型不存在")
			}
			v.modelID = &id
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

func (s *Service) CreateAgent(ctx context.Context, in AgentInput) (*query.Agent, error) {
	known, err := s.connectors.Known(ctx)
	if err != nil {
		return nil, err
	}
	v, err := validateAgent(in, true, known)
	if err != nil {
		return nil, err
	}
	if err := s.checkModel(ctx, v); err != nil {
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
		if v.persona, err = s.nextPersona(ctx); err != nil {
			return nil, err
		}
	}
	a, err := s.q.CreateAgent(ctx, query.CreateAgentParams{
		Name: *v.name, Description: desc, SystemPrompt: *v.systemPrompt,
		Tools: v.tools, ModelID: v.modelID, Skills: v.skills, Computer: v.computer, MaxTurns: maxTurns, Persona: v.persona,
	})
	return &a, err
}

func (s *Service) checkModel(ctx context.Context, v *agentValues) error {
	if v.modelID == nil {
		return nil
	}
	return s.models.Usable(ctx, *v.modelID)
}

func (s *Service) nextPersona(ctx context.Context) (json.RawMessage, error) {
	agents, err := s.q.Agents(ctx)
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

func (s *Service) UpdateAgent(ctx context.Context, id string, in AgentInput) (*query.Agent, error) {
	known, err := s.connectors.Known(ctx)
	if err != nil {
		return nil, err
	}
	v, err := validateAgent(in, false, known)
	if err != nil {
		return nil, err
	}
	if err := s.checkModel(ctx, v); err != nil {
		return nil, err
	}
	a, err := s.q.UpdateAgent(ctx, query.UpdateAgentParams{
		ID: id, Name: v.name, Description: v.description,
		SystemPrompt: v.systemPrompt, Tools: v.tools, MaxTurns: v.maxTurns, Persona: v.persona, SetModel: v.setModel, ModelID: v.modelID, SetSkills: v.setSkills, Skills: v.skills,
		SetComputer: v.setComputer, Computer: v.computer,
	})
	if db.NoRows(err) {
		return nil, apperr.ErrNotFound
	}
	return &a, err
}

type AuditFilter struct {
	Before *time.Time
	// 三种筛选最多用一种：一个工具、全部飞书工具、一个连接器（slug）的全部工具。
	Tool      string
	Feishu    bool
	Connector string
	Limit     int
}

func (s *Service) Audit(ctx context.Context, f AuditFilter) ([]map[string]any, error) {
	p := query.AuditLogParams{Before: f.Before, RowLimit: int32(f.Limit)}
	if f.Tool != "" {
		p.Tools = []string{f.Tool}
	}
	if f.Feishu {
		for _, t := range tools.Feishu {
			p.Tools = append(p.Tools, t.Name)
		}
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
	label := s.label(ctx)
	for _, r := range rows {
		name, _ := r["tool"].(string)
		r["toolLabel"] = label(name)
	}
	return rows, nil
}
