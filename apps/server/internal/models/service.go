// Package models 管理模型服务和模型，并在运行时把智能体引用的模型解析成带密钥的调用配置。
package models

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"orvia/internal/agent"
	"orvia/internal/platform/apperr"
	"orvia/internal/platform/crypto"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
)

type Service struct {
	pool *db.Pool
	q    *query.Queries
	box  *crypto.Box
}

func New(pool *db.Pool, box *crypto.Box) *Service {
	return &Service{pool: pool, q: query.New(pool), box: box}
}

type ServiceView struct {
	ID       string      `json:"id"`
	Name     string      `json:"name"`
	Provider string      `json:"provider"`
	API      Protocol    `json:"api"`
	BaseURL  string      `json:"baseUrl"`
	HasKey   bool        `json:"hasKey"`
	Enabled  bool        `json:"enabled"`
	Models   []ModelView `json:"models"`
}

type ModelView struct {
	ID            string       `json:"id"`
	ServiceID     string       `json:"serviceId"`
	Name          string       `json:"name"`
	Model         string       `json:"model"`
	Vision        bool         `json:"vision"`
	ContextWindow *int32       `json:"contextWindow"`
	CompactLimit  *int32       `json:"compactLimit"`
	MaxOutput     *int32       `json:"maxOutput"`
	Price         *agent.Price `json:"price"`
	IsDefault     bool         `json:"isDefault"`
	Enabled       bool         `json:"enabled"`
	// 引用这个模型的智能体数量。
	UsedBy int32 `json:"usedBy"`
}

type Catalog struct {
	Services []ServiceView `json:"services"`
	Presets  []Preset      `json:"presets"`
}

func (s *Service) List(ctx context.Context, tenantID string) (*Catalog, error) {
	svcs, err := s.q.ModelServices(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.ModelList(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	out := &Catalog{Services: make([]ServiceView, len(svcs)), Presets: Presets}
	index := map[string]int{}
	for i, v := range svcs {
		out.Services[i] = ServiceView{
			ID: v.ID, Name: v.Name, Provider: v.Provider, API: Protocol(v.Api), BaseURL: v.BaseUrl, HasKey: v.HasKey,
			Enabled: v.Enabled, Models: []ModelView{},
		}
		index[v.ID] = i
	}
	for _, m := range rows {
		i, ok := index[m.ServiceID]
		if !ok {
			continue
		}
		out.Services[i].Models = append(out.Services[i].Models, ModelView{
			ID: m.ID, ServiceID: m.ServiceID, Name: m.Name, Model: m.Model,
			Vision: m.Vision, ContextWindow: m.ContextWindow, CompactLimit: m.CompactLimit, MaxOutput: m.MaxOutput, Price: parsePrice(m.Price),
			IsDefault: m.IsDefault, Enabled: m.Enabled, UsedBy: m.UsedBy,
		})
	}
	return out, nil
}

type ServiceInput struct {
	Name     string   `json:"name"`
	Provider string   `json:"provider"`
	API      Protocol `json:"api"`
	BaseURL  string   `json:"baseUrl"`
	// 空字符串表示不修改已有密钥。
	APIKey string `json:"apiKey"`
	// 为 true 时删除已有密钥（该服务不需要密钥）。
	RemoveKey bool  `json:"removeKey"`
	Enabled   *bool `json:"enabled"`
}

func (in *ServiceInput) clean() error {
	in.Name = strings.TrimSpace(in.Name)
	in.APIKey = strings.TrimSpace(in.APIKey)
	if in.Name == "" || utf8.RuneCountInString(in.Name) > 40 {
		return apperr.Invalidf("名称必填，最多 40 个字")
	}
	if presetOf(in.Provider) == nil {
		return apperr.Invalidf("未知的服务商")
	}
	if !in.API.valid() {
		return apperr.Invalidf("接口协议不正确")
	}
	base, err := cleanURL(in.BaseURL)
	if err != nil {
		return err
	}
	in.BaseURL = base
	return nil
}

// cleanURL 只接受 http 和 https：服务端会请求这个地址。
func cleanURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil {
		return "", apperr.Invalidf("接口地址要以 http:// 或 https:// 开头")
	}
	return strings.TrimRight(u.String(), "/"), nil
}

func (s *Service) CreateService(ctx context.Context, tenantID string, in ServiceInput) (string, error) {
	if err := in.clean(); err != nil {
		return "", err
	}
	id, err := s.q.CreateModelService(ctx, query.CreateModelServiceParams{
		TenantID: tenantID, Name: in.Name, Provider: in.Provider,
		Api: string(in.API), BaseUrl: in.BaseURL, Credential: s.seal(in.APIKey),
	})
	if db.UniqueViolation(err) {
		return "", apperr.Invalidf("已经有同名的模型服务")
	}
	return id, err
}

func (s *Service) UpdateService(ctx context.Context, tenantID, id string, in ServiceInput) error {
	if err := in.clean(); err != nil {
		return err
	}
	cur, err := s.q.ModelService(ctx, query.ModelServiceParams{ID: id, TenantID: tenantID})
	if db.NoRows(err) {
		return apperr.ErrNotFound
	}
	if err != nil {
		return err
	}
	// 密钥只属于原地址：地址变了还沿用旧密钥，就等于把密钥发给了新地址。
	if in.BaseURL != cur.BaseUrl && cur.Credential != nil && in.APIKey == "" && !in.RemoveKey {
		return apperr.Invalidf("改了接口地址，需要重新填写密钥")
	}
	enabled := cur.Enabled
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	if !enabled && cur.Enabled {
		used, err := s.q.ServiceInUse(ctx, id)
		if err != nil {
			return err
		}
		if used {
			return apperr.Invalidf("默认模型或智能体正在使用这个服务的模型，不能停用")
		}
	}
	p := query.UpdateModelServiceParams{
		ID: id, TenantID: tenantID, Name: in.Name, Provider: in.Provider, Api: string(in.API),
		BaseUrl: in.BaseURL, Enabled: enabled,
	}
	switch {
	case in.APIKey != "":
		p.SetCredential, p.Credential = true, s.seal(in.APIKey)
	case in.RemoveKey:
		p.SetCredential = true
	}
	err = s.q.UpdateModelService(ctx, p)
	if db.UniqueViolation(err) {
		return apperr.Invalidf("已经有同名的模型服务")
	}
	return err
}

// DeleteService 连同其下的模型一起删除；其中有模型正在使用时拒绝。
func (s *Service) DeleteService(ctx context.Context, tenantID, id string) error {
	return db.Tx(ctx, s.pool, func(tx pgx.Tx) error {
		q := query.New(tx)
		if _, err := q.ModelService(ctx, query.ModelServiceParams{ID: id, TenantID: tenantID}); db.NoRows(err) {
			return apperr.ErrNotFound
		} else if err != nil {
			return err
		}
		used, err := q.ServiceInUse(ctx, id)
		if err != nil {
			return err
		}
		if used {
			return apperr.Invalidf("默认模型或智能体正在使用这个服务的模型，不能删除")
		}
		if err := q.DeleteServiceModels(ctx, id); err != nil {
			return err
		}
		_, err = q.DeleteModelService(ctx, query.DeleteModelServiceParams{ID: id, TenantID: tenantID})
		return err
	})
}

type ModelInput struct {
	Name          string       `json:"name"`
	Model         string       `json:"model"`
	Vision        bool         `json:"vision"`
	ContextWindow *int32       `json:"contextWindow"`
	CompactLimit  *int32       `json:"compactLimit"`
	MaxOutput     *int32       `json:"maxOutput"`
	Price         *agent.Price `json:"price"`
	Enabled       *bool        `json:"enabled"`
}

func (in *ModelInput) clean() (json.RawMessage, error) {
	in.Model = strings.TrimSpace(in.Model)
	in.Name = strings.TrimSpace(in.Name)
	if in.Model == "" || len(in.Model) > 200 {
		return nil, apperr.Invalidf("模型名必填")
	}
	if in.Name == "" {
		in.Name = in.Model
	}
	if utf8.RuneCountInString(in.Name) > 60 {
		return nil, apperr.Invalidf("显示名最多 60 个字")
	}
	if err := between(in.ContextWindow, 8000, 10_000_000, "上下文窗口"); err != nil {
		return nil, err
	}
	if err := between(in.CompactLimit, 8000, 10_000_000, "整理上限"); err != nil {
		return nil, err
	}
	if err := between(in.MaxOutput, 256, 1_000_000, "最长回答"); err != nil {
		return nil, err
	}
	if in.Price == nil {
		return nil, nil
	}
	p := in.Price
	for _, v := range []float64{p.Input, p.Output, p.CacheRead, p.CacheWrite} {
		if v < 0 || v > 10_000 {
			return nil, apperr.Invalidf("单价要在 0 到 10000 美元 / 百万 token 之间")
		}
	}
	raw, _ := json.Marshal(p)
	return raw, nil
}

func between(v *int32, lo, hi int32, label string) error {
	if v != nil && (*v < lo || *v > hi) {
		return apperr.Invalidf("%s要在 %d 到 %d 之间", label, lo, hi)
	}
	return nil
}

// CreateModel 新建模型。租户还没有默认模型时，第一个模型成为默认模型。
func (s *Service) CreateModel(ctx context.Context, tenantID, serviceID string, in ModelInput) (string, error) {
	price, err := in.clean()
	if err != nil {
		return "", err
	}
	var id string
	err = db.Tx(ctx, s.pool, func(tx pgx.Tx) error {
		q := query.New(tx)
		if _, err := q.ModelService(ctx, query.ModelServiceParams{ID: serviceID, TenantID: tenantID}); db.NoRows(err) {
			return apperr.ErrNotFound
		} else if err != nil {
			return err
		}
		if id, err = q.CreateModel(ctx, query.CreateModelParams{
			TenantID: tenantID, ServiceID: serviceID, Name: in.Name, Model: in.Model,
			Vision: in.Vision, ContextWindow: in.ContextWindow, CompactLimit: in.CompactLimit, MaxOutput: in.MaxOutput, Price: price,
		}); err != nil {
			return err
		}
		_, err = q.ResolveModel(ctx, query.ResolveModelParams{TenantID: tenantID})
		if db.NoRows(err) {
			_, err = q.SetDefaultModel(ctx, query.SetDefaultModelParams{ID: id, TenantID: tenantID})
		}
		return err
	})
	if db.UniqueViolation(err) {
		return "", apperr.Invalidf("这个服务下已经有这个模型")
	}
	return id, err
}

func (s *Service) UpdateModel(ctx context.Context, tenantID, id string, in ModelInput) error {
	price, err := in.clean()
	if err != nil {
		return err
	}
	cur, err := s.q.TenantModel(ctx, query.TenantModelParams{ID: id, TenantID: tenantID})
	if db.NoRows(err) {
		return apperr.ErrNotFound
	}
	if err != nil {
		return err
	}
	enabled := cur.Enabled
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	if !enabled && cur.Enabled {
		used, err := s.q.ModelInUse(ctx, id)
		if err != nil {
			return err
		}
		if used {
			return apperr.Invalidf("这个模型是默认模型，或有智能体在用，不能停用")
		}
	}
	err = s.q.UpdateModel(ctx, query.UpdateModelParams{
		ID: id, TenantID: tenantID, Name: in.Name, Model: in.Model, Vision: in.Vision,
		ContextWindow: in.ContextWindow, CompactLimit: in.CompactLimit, MaxOutput: in.MaxOutput, Price: price, Enabled: enabled,
	})
	if db.UniqueViolation(err) {
		return apperr.Invalidf("这个服务下已经有这个模型")
	}
	return err
}

func (s *Service) DeleteModel(ctx context.Context, tenantID, id string) error {
	return db.Tx(ctx, s.pool, func(tx pgx.Tx) error {
		q := query.New(tx)
		if _, err := q.TenantModel(ctx, query.TenantModelParams{ID: id, TenantID: tenantID}); db.NoRows(err) {
			return apperr.ErrNotFound
		} else if err != nil {
			return err
		}
		used, err := q.ModelInUse(ctx, id)
		if err != nil {
			return err
		}
		if used {
			return apperr.Invalidf("这个模型是默认模型，或有智能体在用，不能删除")
		}
		_, err = q.DeleteModel(ctx, query.DeleteModelParams{ID: id, TenantID: tenantID})
		return err
	})
}

func (s *Service) SetDefault(ctx context.Context, tenantID, id string) error {
	if err := s.Usable(ctx, tenantID, id); err != nil {
		return err
	}
	return db.Tx(ctx, s.pool, func(tx pgx.Tx) error {
		q := query.New(tx)
		if err := q.ClearDefaultModel(ctx, tenantID); err != nil {
			return err
		}
		_, err := q.SetDefaultModel(ctx, query.SetDefaultModelParams{ID: id, TenantID: tenantID})
		return err
	})
}

// Usable 确认模型属于该租户，并且模型和它的服务都已启用。智能体只能引用可用的模型。
func (s *Service) Usable(ctx context.Context, tenantID, id string) error {
	row, err := s.q.ResolveModel(ctx, query.ResolveModelParams{TenantID: tenantID, ModelID: &id})
	if db.NoRows(err) {
		return apperr.Invalidf("模型不存在")
	}
	if err != nil {
		return err
	}
	if !row.Enabled || !row.ServiceEnabled {
		return apperr.Invalidf("模型「%s」已停用", row.Name)
	}
	return nil
}

func (s *Service) seal(key string) *string {
	if key == "" {
		return nil
	}
	sealed := s.box.Encrypt(key)
	return &sealed
}

func parsePrice(raw json.RawMessage) *agent.Price {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var p agent.Price
	if json.Unmarshal(raw, &p) != nil {
		return nil
	}
	return &p
}
