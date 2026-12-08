package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"orvia/internal/agent"
	"orvia/internal/platform/config"
	"orvia/internal/platform/crypto"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
	"orvia/internal/runs"
	"orvia/internal/tools"
)

func ask(ctx context.Context, cfg *config.Config, prompt string) error {
	if prompt == "" {
		return errors.New(`usage: orvia ask "<message>"`)
	}
	if cfg.LLM.APIKey == "" {
		return errors.New("LLM_API_KEY is not set")
	}
	model, err := agent.NewModel(agent.ModelConfig{API: cfg.LLM.API, Provider: cfg.LLM.Provider, Model: cfg.LLM.Model, BaseURL: cfg.LLM.BaseURL}, cfg.LLM.APIKey, cfg.LLM.MaxTokens)
	if err != nil {
		return err
	}
	printed := 0
	res := agent.Run(ctx, agent.RunOptions{
		Model:  model,
		System: runs.DefaultSystemPrompt + runs.RunContext("feishu_p2p", "命令行用户", nil),
		// 仅挂载不依赖飞书身份或外部服务的工具。
		Tools:  []*agent.Tool{tools.CurrentTime()},
		Prompt: runs.Stamp(time.Now()) + prompt,
		OnEvent: func(e agent.Event) {
			switch e.Type {
			case "text":
				fmt.Print(e.Text[printed:])
				printed = len(e.Text)
			case "tool_start":
				fmt.Printf("\n[tool] %s %v\n", e.Name, e.Args)
				printed = 0
			case "tool_end":
				fmt.Printf("[tool] → %s (error=%v) %d ms\n", e.Output, e.IsError, e.DurationMs)
			}
		},
	})
	fmt.Println()
	status := "ok"
	if res.Error != "" {
		status = "error: " + res.Error
	}
	fmt.Fprintf(os.Stderr, "\n%s · %d in / %d out tokens · %d messages\n", status, res.Usage.Input, res.Usage.Output, len(res.Messages))
	if res.Error != "" {
		return errors.New(res.Error)
	}
	return nil
}

// describer 返回一个调用默认模型完成单次问答的函数；未配置模型密钥时返回 nil。
func describer(cfg *config.Config) func(ctx context.Context, system, prompt string) (string, error) {
	if cfg.LLM.APIKey == "" {
		return nil
	}
	return func(ctx context.Context, system, prompt string) (string, error) {
		model, err := agent.NewModel(agent.ModelConfig{API: cfg.LLM.API, Provider: cfg.LLM.Provider, Model: cfg.LLM.Model, BaseURL: cfg.LLM.BaseURL}, cfg.LLM.APIKey, cfg.LLM.MaxTokens)
		if err != nil {
			return "", err
		}
		msg := model.Stream(ctx, agent.Request{System: system, Messages: []agent.Message{agent.UserMessage(prompt)}}, func(agent.Delta) {})
		if msg.ErrorMessage != "" {
			return "", errors.New(msg.ErrorMessage)
		}
		return msg.Text(), nil
	}
}

func devSession(ctx context.Context, cfg *config.Config, args []string) error {
	if os.Getenv("NODE_ENV") == "production" || os.Getenv("APP_ENV") == "production" {
		return errors.New("refusing to run in production")
	}
	name, role := "测试用户", "admin"
	if len(args) > 0 {
		name = args[0]
	}
	if len(args) > 1 && args[1] == "member" {
		role = "member"
	}
	pool, err := db.Open(ctx, cfg.DatabaseURL, 2)
	if err != nil {
		return err
	}
	defer pool.Close()
	q := query.New(pool)
	tenantID, err := q.FirstTenant(ctx)
	if err != nil {
		return errors.New("start the server once first (it creates the tenant)")
	}
	userID, err := q.UserByName(ctx, query.UserByNameParams{TenantID: tenantID, Name: name})
	if db.NoRows(err) {
		userID, err = q.CreateUser(ctx, query.CreateUserParams{TenantID: tenantID, Name: name, Role: role})
	}
	if err != nil {
		return err
	}
	token := crypto.RandomToken()
	if err := q.CreateSession(ctx, query.CreateSessionParams{TenantID: tenantID, UserID: userID, TokenHash: crypto.SHA256Hex(token),
		ExpiresAt: time.Now().Add(7 * 24 * time.Hour)}); err != nil {
		return err
	}
	fmt.Printf("orvia_sid=%s\n", token)
	return nil
}
