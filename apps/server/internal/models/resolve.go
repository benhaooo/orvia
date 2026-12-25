package models

import (
	"context"
	"errors"
	"fmt"
	"time"

	"orvia/internal/agent"
	"orvia/internal/platform/apperr"
	"orvia/internal/platform/db"
)

// UnavailableError 表示配置导致模型不能用（没有默认模型、模型或服务已停用）。Msg 可以直接给员工看。
type UnavailableError struct{ Msg string }

func (e *UnavailableError) Error() string { return e.Msg }

func IsUnavailable(err error) (*UnavailableError, bool) {
	return errors.AsType[*UnavailableError](err)
}

// Resolve 返回模型的调用配置，密钥取自模型所属的服务。modelID 为 nil 时取默认模型。
func (s *Service) Resolve(ctx context.Context, modelID *string) (agent.ModelConfig, error) {
	row, err := s.q.ResolveModel(ctx, modelID)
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
func (s *Service) Complete(ctx context.Context, system, prompt string) (string, error) {
	cfg, err := s.Resolve(ctx, nil)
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
func (s *Service) Test(ctx context.Context, in TestInput) (*TestResult, error) {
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
		cur, err := s.q.ModelService(ctx, in.ServiceID)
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
