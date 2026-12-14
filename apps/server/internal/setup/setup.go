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
	"orvia/internal/tasks"
)

func Prepare(ctx context.Context, pool *db.Pool, cfg *config.Config, box *crypto.Box) error {
	if err := db.Migrate(ctx, pool); err != nil {
		return err
	}
	return db.Tx(ctx, pool, func(tx pgx.Tx) error {
		q := query.New(tx)
		// 使用全局锁串行化初始化，防止多个 gateway 同时启动时重复创建租户。
		if err := q.SetupLock(ctx); err != nil {
			return err
		}
		tenantID, err := q.FirstTenant(ctx)
		if db.NoRows(err) {
			tenantID, err = q.CreateTenant(ctx, query.CreateTenantParams{Slug: "default", Name: "默认企业"})
		}
		if err != nil {
			return err
		}
		var agentID string
		first, err := q.FirstAgent(ctx, tenantID)
		switch {
		case err == nil:
			agentID = first.ID
		case db.NoRows(err):
			tools, _ := json.Marshal(runs.DefaultTools)
			look, _ := json.Marshal(persona.Default())
			a, err := q.CreateAgent(ctx, query.CreateAgentParams{
				TenantID: tenantID, Name: "办公助手", Description: "回答问题、帮忙办事",
				SystemPrompt: runs.DefaultSystemPrompt, Tools: tools, MaxTurns: agent.DefaultMaxTurns, Persona: look,
			})
			if err != nil {
				return err
			}
			agentID = a.ID
		default:
			return err
		}

		if err := importFeishuApp(ctx, q, cfg, box, tenantID, agentID); err != nil {
			return err
		}
		return models.ImportEnv(ctx, q, box, cfg.LLM, tenantID)
	})
}

// 首次启动时将环境变量中的飞书应用加密导入数据库；此后统一由管理后台维护。
func importFeishuApp(ctx context.Context, q *query.Queries, cfg *config.Config, box *crypto.Box, tenantID, agentID string) error {
	f := cfg.Feishu
	if f.AppID == "" || f.AppSecret == "" {
		return nil
	}
	settings := feishu.ChannelSettings{Edition: cfg.Edition()}
	secret := box.Encrypt(f.AppSecret)
	ch, err := q.FeishuChannelByApp(ctx, f.AppID)
	if db.NoRows(err) {
		raw, _ := json.Marshal(settings)
		return q.CreateChannel(ctx, query.CreateChannelParams{
			TenantID: tenantID, Type: "feishu", Name: "飞书机器人", AppID: f.AppID,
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
