package admin

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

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

// ToolCatalog 是智能体可以勾选的全部工具。
type ToolCatalog struct {
	General []tools.Definition `json:"general"`
	// 全部飞书工具，包括关掉的；没有接入飞书时为 null。
	Feishu []tools.FeishuTool `json:"feishu"`
	// 飞书接入没有停用。停用时飞书工具都用不了，但勾选留着。
	FeishuEnabled bool                      `json:"feishuEnabled"`
	Connectors    []connectors.CatalogGroup `json:"connectors"`
}

func (s *Service) Tools(ctx context.Context) (*ToolCatalog, error) {
	groups, err := s.connectors.Catalog(ctx)
	if err != nil {
		return nil, err
	}
	c := &ToolCatalog{General: tools.General, Connectors: groups}
	app, err := s.q.FeishuApp(ctx)
	if db.NoRows(err) {
		return c, nil
	}
	if err != nil {
		return nil, err
	}
	c.FeishuEnabled = app.Enabled
	c.Feishu, err = tools.FeishuTools(ctx, s.q)
	return c, err
}

type Overview struct {
	Days   int `json:"days"`
	Totals struct {
		query.OverviewTotalsRow
		ToolCalls  int32 `json:"toolCalls"`
		ToolErrors int32 `json:"toolErrors"`
	} `json:"totals"`
	Daily       json.RawMessage      `json:"daily"`
	ByAgent     json.RawMessage      `json:"byAgent"`
	ByUser      json.RawMessage      `json:"byUser"`
	ByTool      []query.ToolStatsRow `json:"byTool"`
	ByEntry     json.RawMessage      `json:"byEntry"`
	ByConnector json.RawMessage      `json:"byConnector"`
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
	if o.ByTool, err = s.q.ToolStats(ctx, int32(days)); err != nil {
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

// Agent 是智能体的配置，带上勾选的工具。
type Agent struct {
	query.Agent
	Tools []string `json:"tools"`
}

func (s *Service) Agents(ctx context.Context) ([]Agent, error) {
	rows, err := s.q.Agents(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Agent, len(rows))
	for i, r := range rows {
		out[i] = Agent{r.Agent, r.Tools}
	}
	return out, nil
}

// AgentInput 同时用于创建与部分更新；更新时未传入的字段保持原值不变。
type AgentInput struct {
	Name         *string `json:"name"`
	Description  *string `json:"description"`
	SystemPrompt *string `json:"systemPrompt"`
	// 勾选的工具名：通用工具、飞书工具和连接器工具。临时关闭的也可以带上，会原样保留。
	Tools           *[]string `json:"tools"`
	ComputerEnabled *bool     `json:"computerEnabled"`
	WebSearch       *bool     `json:"webSearch"`
	Visuals         *bool     `json:"visuals"`
	// 模型 id；null 表示使用默认模型，不传表示不修改。
	ModelID json.RawMessage `json:"modelId"`
	// 允许使用的技能列表；null 表示开放所有已启用的技能。
	Skills json.RawMessage `json:"skills"`
	// 电脑的规格和网络；null 表示沿用系统默认配置。
	Computer json.RawMessage `json:"computer"`
	MaxTurns *int32          `json:"maxTurns"`
	// 智能体外观形象；新建时若未指定，则自动分配首个未被其他智能体占用的形象。
	Persona json.RawMessage `json:"persona"`
}

type agentValues struct {
	name, description, systemPrompt *string
	setModel                        bool
	modelID                         *string
	setSkills                       bool
	skills                          json.RawMessage
	setComputer                     bool
	computer                        json.RawMessage
	maxTurns                        *int32
	persona                         json.RawMessage
}

func validateAgent(b AgentInput, creating bool) (*agentValues, error) {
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

func (s *Service) CreateAgent(ctx context.Context, in AgentInput) (*Agent, error) {
	v, err := validateAgent(in, true)
	if err != nil {
		return nil, err
	}
	if err := s.checkModel(ctx, v); err != nil {
		return nil, err
	}
	if v.persona == nil {
		if v.persona, err = s.nextPersona(ctx); err != nil {
			return nil, err
		}
	}
	p := query.CreateAgentParams{
		Name: *v.name, Description: value(v.description), SystemPrompt: *v.systemPrompt, ModelID: v.modelID, Skills: v.skills,
		ComputerEnabled: value(in.ComputerEnabled), WebSearch: value(in.WebSearch), Visuals: value(in.Visuals), Computer: v.computer,
		MaxTurns: cmp.Or(value(v.maxTurns), agent.DefaultMaxTurns), Persona: v.persona,
	}
	return s.saveAgent(ctx, in.Tools, func(q *query.Queries) (query.Agent, error) { return q.CreateAgent(ctx, p) })
}

func value[T any](p *T) (v T) {
	if p != nil {
		v = *p
	}
	return v
}

// saveAgent 在一个事务里写入智能体和它勾选的工具；names 为 nil 时不改工具。
func (s *Service) saveAgent(ctx context.Context, names *[]string, write func(*query.Queries) (query.Agent, error)) (*Agent, error) {
	var out Agent
	err := db.Tx(ctx, s.pool, func(tx pgx.Tx) error {
		q := query.New(tx)
		a, err := write(q)
		if err != nil {
			return err
		}
		if names != nil {
			if err := setTools(ctx, q, a.ID, *names); err != nil {
				return err
			}
		}
		chosen, err := q.AgentTools(ctx, a.ID)
		out = Agent{a, chosen}
		return err
	})
	return &out, err
}

func setTools(ctx context.Context, q *query.Queries, agentID string, names []string) error {
	p := query.AddAgentToolsParams{AgentID: agentID, Own: []string{}, External: []string{}}
	names = slices.Compact(slices.Sorted(slices.Values(names)))
	for _, name := range names {
		if tools.Find(name) != nil {
			p.Own = append(p.Own, name)
		} else {
			p.External = append(p.External, name)
		}
	}
	if err := q.ClearAgentTools(ctx, agentID); err != nil {
		return err
	}
	n, err := q.AddAgentTools(ctx, p)
	if err == nil && int(n) != len(names) {
		return apperr.Invalidf("选中的工具里有的已经删除，请刷新页面后重新选择")
	}
	return err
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
		if p, ok := persona.Parse(a.Agent.Persona); ok {
			used = append(used, p)
		}
	}
	return json.Marshal(persona.Next(used))
}

func (s *Service) UpdateAgent(ctx context.Context, id string, in AgentInput) (*Agent, error) {
	v, err := validateAgent(in, false)
	if err != nil {
		return nil, err
	}
	if err := s.checkModel(ctx, v); err != nil {
		return nil, err
	}
	p := query.UpdateAgentParams{
		ID: id, Name: v.name, Description: v.description, SystemPrompt: v.systemPrompt, MaxTurns: v.maxTurns, Persona: v.persona,
		SetModel: v.setModel, ModelID: v.modelID, SetSkills: v.setSkills, Skills: v.skills,
		ComputerEnabled: in.ComputerEnabled, WebSearch: in.WebSearch, Visuals: in.Visuals, SetComputer: v.setComputer, Computer: v.computer,
	}
	a, err := s.saveAgent(ctx, in.Tools, func(q *query.Queries) (query.Agent, error) { return q.UpdateAgent(ctx, p) })
	if db.NoRows(err) {
		return nil, apperr.ErrNotFound
	}
	return a, err
}

type AuditFilter struct {
	Before *time.Time
	// 四种筛选最多用一种：一个工具、全部飞书工具、「电脑」的全部工具、一个连接器的全部工具。
	Tool        string
	Feishu      bool
	Computer    bool
	ConnectorID string
	Limit       int
}

func (s *Service) Audit(ctx context.Context, f AuditFilter) (json.RawMessage, error) {
	p := query.AuditLogParams{Before: f.Before, RowLimit: int32(f.Limit)}
	switch {
	case f.Tool != "":
		p.Tools = []string{f.Tool}
	case f.Feishu:
		for _, t := range tools.Feishu {
			p.Tools = append(p.Tools, t.Name)
		}
	case f.Computer:
		for _, t := range sandbox.Tools() {
			p.Tools = append(p.Tools, t.Name)
		}
	case f.ConnectorID != "":
		p.ConnectorID = &f.ConnectorID
	}
	return s.q.AuditLog(ctx, p)
}
