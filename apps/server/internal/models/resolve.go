package models

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"orvia/internal/agent"
	"orvia/internal/platform/apperr"
	"orvia/internal/platform/config"
	"orvia/internal/platform/crypto"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
)

// UnavailableError 表示配置导致模型不能用（没有默认模型、模型或服务已停用）。Msg 可以直接给员工看。
type UnavailableError struct{ Msg string }

func (e *UnavailableError) Error() string { return e.Msg }

func IsUnavailable(err error) (*UnavailableError, bool) {
	return errors.AsType[*UnavailableError](err)
}

// Resolve 返回模型的调用配置，密钥取自模型所属的服务。modelID 为 nil 时取默认模型。
func (s *Service) Resolve(ctx context.Context, tenantID string, modelID *string) (agent.ModelConfig, error) {
	row, err := s.q.ResolveModel(ctx, query.ResolveModelParams{TenantID: tenantID, ModelID: modelID})
	if db.NoRows(err) {
		if modelID == nil {
			return agent.ModelConfig{}, &UnavailableError{Msg: "还没有配置默认模型，请联系管理员在后台「模型」页添加。"}
		}
		return agent.ModelConfig{}, &UnavailableError{Msg: "这个智能体选的模型不存在了，请联系管理员。"}
	}
	if err != nil {
		return agent.ModelConfig{}, err
	}
	if !row.Enabled || !row.ServiceEnabled {
		return agent.ModelConfig{}, &UnavailableError{Msg: fmt.Sprintf("模型「%s」已停用，请联系管理员。", row.Name)}
	}
	key, err := s.open(row.Credential)
	if err != nil {
		return agent.ModelConfig{}, err
	}
	cfg := agent.ModelConfig{
		API: row.Api, Provider: row.Provider, Model: row.Model, BaseURL: row.BaseUrl, APIKey: key, Vision: row.Vision,
		ContextWindow: intOf(row.ContextWindow), CompactLimit: intOf(row.CompactLimit), MaxOutput: intOf(row.MaxOutput),
	}
	if p := parsePrice(row.Price); p != nil {
		cfg.Price = *p
	}
	return cfg, nil
}

// Complete 用默认模型完成一次不带工具的问答，用于生成技能名片这类后台任务。
func (s *Service) Complete(ctx context.Context, tenantID, system, prompt string) (string, error) {
	cfg, err := s.Resolve(ctx, tenantID, nil)
	if err != nil {
		return "", err
	}
	m, err := agent.NewModel(cfg)
	if err != nil {
		return "", err
	}
	msg := m.Stream(ctx, agent.Request{System: system, Messages: []agent.Message{agent.UserMessage(prompt)}}, func(agent.Delta) {})
	if msg.ErrorMessage != "" {
		return "", errors.New(msg.ErrorMessage)
	}
	return msg.Text(), nil
}

type TestInput struct {
	// 测试已保存的服务时传入；留空表示测试一个还没保存的服务。
	ServiceID string   `json:"serviceId"`
	Provider  string   `json:"provider"`
	API       Protocol `json:"api"`
	BaseURL   string   `json:"baseUrl"`
	APIKey    string   `json:"apiKey"`
	Model     string   `json:"model"`
}

type TestResult struct {
	OK      bool   `json:"ok"`
	Message string `json:"message"`
	Ms      int64  `json:"ms"`
}

// Test 用表单中的值发一次最小请求。没填密钥时沿用已保存的密钥，但只限地址没变。
func (s *Service) Test(ctx context.Context, tenantID string, in TestInput) (*TestResult, error) {
	in.APIKey = trim(in.APIKey)
	in.Model = trim(in.Model)
	if presetOf(in.Provider) == nil || !in.API.valid() {
		return nil, apperr.Invalidf("服务商或接口协议不正确")
	}
	base, err := cleanURL(in.BaseURL)
	if err != nil {
		return nil, err
	}
	if in.Model == "" {
		return nil, apperr.Invalidf("填一个模型名再测试")
	}
	key := in.APIKey
	if key == "" && in.ServiceID != "" {
		cur, err := s.q.ModelService(ctx, query.ModelServiceParams{ID: in.ServiceID, TenantID: tenantID})
		if db.NoRows(err) {
			return nil, apperr.ErrNotFound
		}
		if err != nil {
			return nil, err
		}
		if cur.Credential != nil && cur.BaseUrl != base {
			return nil, apperr.Invalidf("改了接口地址，需要重新填写密钥")
		}
		if key, err = s.open(cur.Credential); err != nil {
			return nil, err
		}
	}
	m, err := agent.NewModel(agent.ModelConfig{API: string(in.API), Provider: in.Provider, Model: in.Model, BaseURL: base, APIKey: key, MaxOutput: 16})
	if err != nil {
		return nil, apperr.Invalidf("%v", err)
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	start := time.Now()
	msg := m.Stream(ctx, agent.Request{Messages: []agent.Message{agent.UserMessage("ping")}}, func(agent.Delta) {})
	res := &TestResult{OK: msg.ErrorMessage == "", Ms: time.Since(start).Milliseconds()}
	if !res.OK {
		res.Message = msg.ErrorMessage
	}
	return res, nil
}

// ImportEnv 在首次启动时把 LLM_* 导入为第一个模型服务和默认模型。之后以后台为准，环境变量不再读取。
func ImportEnv(ctx context.Context, q *query.Queries, box *crypto.Box, llm config.LLM, tenantID string) error {
	if llm.APIKey == "" || llm.Model == "" {
		return nil
	}
	has, err := q.HasModelServices(ctx, tenantID)
	if err != nil || has {
		return err
	}
	api := envProtocol(llm.API, llm.Provider)
	preset := presetOf(llm.Provider)
	if preset == nil {
		preset = presetOf(ProviderCustom)
	}
	base := llm.BaseURL
	if base == "" {
		base = preset.BaseURL
	}
	if base, err = cleanURL(base); err != nil {
		slog.Warn("LLM_* not imported: set LLM_BASE_URL", "provider", llm.Provider, "err", err)
		return nil
	}
	sealed := box.Encrypt(llm.APIKey)
	sid, err := q.CreateModelService(ctx, query.CreateModelServiceParams{
		TenantID: tenantID, Name: preset.Name, Provider: preset.Provider,
		Api: string(api), BaseUrl: base, Credential: &sealed,
	})
	if err != nil {
		return err
	}
	p := query.CreateModelParams{
		TenantID: tenantID, ServiceID: sid, Name: llm.Model, Model: llm.Model, Vision: llm.Vision,
		ContextWindow: int32Of(llm.ContextWindow), CompactLimit: int32Of(llm.CompactLimit), MaxOutput: int32Of(llm.MaxTokens),
	}
	if known := preset.model(llm.Model); known != nil {
		p.Name = known.Name
		if p.ContextWindow == nil {
			p.ContextWindow = int32Of(known.ContextWindow)
		}
		if known.Price != nil {
			p.Price = priceJSON(known.Price)
		}
	}
	id, err := q.CreateModel(ctx, p)
	if err != nil {
		return err
	}
	_, err = q.SetDefaultModel(ctx, query.SetDefaultModelParams{ID: id, TenantID: tenantID})
	if err == nil {
		slog.Info("imported LLM_* as the default model", "model", llm.Model)
	}
	return err
}

// envProtocol 沿用环境变量的写法：LLM_API 为空时按服务商推断。
func envProtocol(api, provider string) Protocol {
	switch api {
	case "anthropic", "google", "openai":
		return Protocol(api)
	case "gemini":
		return ProtocolGoogle
	}
	switch provider {
	case "anthropic":
		return ProtocolAnthropic
	case "google", "gemini":
		return ProtocolGoogle
	}
	return ProtocolOpenAI
}

func (s *Service) open(sealed *string) (string, error) {
	if sealed == nil {
		return "", nil
	}
	key, err := s.box.Decrypt(*sealed)
	if err != nil {
		return "", fmt.Errorf("decrypt model key: %w", err)
	}
	return key, nil
}
