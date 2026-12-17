package setup

import (
	"context"
	"encoding/json"
	"log/slog"

	"github.com/jackc/pgx/v5"

	"orvia/internal/agent"
	"orvia/internal/feishu"
	"orvia/internal/models"
	"orvia/internal/persona"
	"orvia/internal/platform/config"
	"orvia/internal/platform/crypto"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
	"orvia/internal/runs"
	"orvia/internal/sandbox"
	"orvia/internal/tasks"
)

func Prepare(ctx context.Context, pool *db.Pool, cfg *config.Config, box *crypto.Box) error {
	if err := db.Migrate(ctx, pool); err != nil {
		return err
	}
	return db.Tx(ctx, pool, func(tx pgx.Tx) error {
		q := query.New(tx)
		// 使用全局锁串行化初始化，防止多个 gateway 同时启动时重复初始化。
		if err := q.SetupLock(ctx); err != nil {
			return err
		}
		if err := q.EnsureDeployment(ctx, "默认企业"); err != nil {
			return err
		}
		// 全新安装时建一个起步用的智能体；之后智能体完全由管理员维护。
		var agentID string
		has, err := q.HasAgents(ctx)
		if err != nil {
			return err
		}
		if !has {
			tools, _ := json.Marshal(runs.DefaultTools)
			look, _ := json.Marshal(persona.Default())
			a, err := q.CreateAgent(ctx, query.CreateAgentParams{
				Name: "办公助手", Description: "回答问题、帮忙办事",
				SystemPrompt: runs.DefaultSystemPrompt, Tools: tools, MaxTurns: agent.DefaultMaxTurns, Persona: look,
			})
			if err != nil {
				return err
			}
			agentID = a.ID
		}

		if err := importFeishuApp(ctx, q, cfg, box, agentID); err != nil {
			return err
		}
		if err := sandbox.ImportEnv(ctx, q, box, cfg.Sandbox); err != nil {
			return err
		}
		return models.ImportEnv(ctx, q, box, cfg.LLM)
	})
}

// 全新安装时将环境变量中的飞书应用加密导入数据库，由起步智能体（agentID）回复；此后统一由管理后台维护。
func importFeishuApp(ctx context.Context, q *query.Queries, cfg *config.Config, box *crypto.Box, agentID string) error {
	f := cfg.Feishu
	if f.AppID == "" || f.AppSecret == "" {
		return nil
	}
	settings := feishu.ChannelSettings{Edition: cfg.Edition()}
	secret := box.Encrypt(f.AppSecret)
	ch, err := q.FeishuChannelByApp(ctx, f.AppID)
	if db.NoRows(err) {
		if agentID == "" {
			return nil
		}
		raw, _ := json.Marshal(settings)
		return q.CreateChannel(ctx, query.CreateChannelParams{
			Type: "feishu", Name: "飞书机器人", AppID: f.AppID,
			Secret: &secret, Settings: raw, AgentID: agentID, Enabled: true,
		})
	}
	if err != nil || ch.Secret != nil {
		return err
	}
	var stored feishu.ChannelSettings
	_ = json.Unmarshal(ch.Settings, &stored)
	if stored.Edition != "" {
		settings.Edition = stored.Edition
	}
	raw, _ := json.Marshal(settings)
	return q.SetChannelSecret(ctx, query.SetChannelSecretParams{ID: ch.ID, Secret: &secret, Settings: raw})
}

func Finish(ctx context.Context, ts *tasks.Service) {
	if err := ts.Backfill(ctx); err != nil {
		slog.Warn("backfill task schedule", "err", err)
	}
}
