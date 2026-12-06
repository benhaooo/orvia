// Package setup brings a database to a usable state at gateway start: migrations, a tenant and an agent, the
// Feishu app from the environment, and data written by earlier versions that needs filling in.
package setup

import (
	"context"
	"encoding/json"
	"log/slog"

	"github.com/jackc/pgx/v5"

	"orvia/internal/agent"
	"orvia/internal/feishu"
	"orvia/internal/persona"
	"orvia/internal/platform/config"
	"orvia/internal/platform/crypto"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
	"orvia/internal/runs"
	"orvia/internal/tasks"
)

// Prepare runs migrations and makes sure the minimum setup exists.
func Prepare(ctx context.Context, pool *db.Pool, cfg *config.Config, box *crypto.Box) error {
	if err := db.Migrate(ctx, pool); err != nil {
		return err
	}
	return db.Tx(ctx, pool, func(tx pgx.Tx) error {
		q := query.New(tx)
		// One process at a time, so two gateways starting together don't both create a tenant.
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
		agentID := ""
		first, err := q.FirstAgent(ctx, tenantID)
		switch {
		case err == nil:
			agentID = first.ID
		case db.NoRows(err):
			tools, _ := json.Marshal(runs.DefaultTools)
			look, _ := json.Marshal(persona.Default())
			a, err := q.CreateAgent(ctx, query.CreateAgentParams{TenantID: tenantID, Name: "办公助手", Description: "在飞书里回答问题、帮忙办事",
				SystemPrompt: runs.DefaultSystemPrompt, Tools: tools, MaxTurns: agent.DefaultMaxTurns, Persona: look})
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
		return backfillFeishuEvents(ctx, q)
	})
}

// importFeishuApp stores a Feishu app given in the environment once (secret encrypted); after that the admin
// console manages it.
func importFeishuApp(ctx context.Context, q *query.Queries, cfg *config.Config, box *crypto.Box, tenantID, agentID string) error {
	f := cfg.Feishu
	if f.AppID == "" || f.AppSecret == "" {
		return nil
	}
	settings := feishu.ChannelSettings{Edition: cfg.Edition(), UserScopes: f.UserScopes}
	secret := box.Encrypt(f.AppSecret)
	ch, err := q.FeishuChannelByApp(ctx, f.AppID)
	if db.NoRows(err) {
		raw, _ := json.Marshal(settings)
		return q.CreateChannel(ctx, query.CreateChannelParams{TenantID: tenantID, Type: "feishu", Name: "飞书机器人", AppID: f.AppID,
			Secret: &secret, Settings: raw, AgentID: agentID, Enabled: true})
	}
	if err != nil || ch.Secret != nil {
		return err
	}
	var stored feishu.ChannelSettings
	_ = json.Unmarshal(ch.Settings, &stored)
	if stored.Edition != "" {
		settings.Edition = stored.Edition
	}
	if len(stored.UserScopes) > 0 {
		settings.UserScopes = stored.UserScopes
	}
	raw, _ := json.Marshal(settings)
	return q.SetChannelSecret(ctx, query.SetChannelSecretParams{ID: ch.ID, Secret: &secret, Settings: raw})
}

// Finish does what may call out or take a while, after the transaction above.
func Finish(ctx context.Context, ts *tasks.Service) {
	if err := ts.Backfill(ctx); err != nil {
		slog.Warn("backfill task schedule", "err", err)
	}
}

// backfillFeishuEvents: Feishu conversations from before they were mirrored to the web have messages but no UI
// events. Rebuild them once (user line, the assistant's text, end of run), so they can be read on the web.
func backfillFeishuEvents(ctx context.Context, q *query.Queries) error {
	if err := q.BackfillDirectChatOwners(ctx); err != nil {
		return err
	}
	convs, err := q.FeishuConversationsWithoutEvents(ctx)
	if err != nil {
		return err
	}
	for _, c := range convs {
		runList, err := q.FinishedRuns(ctx, c.ID)
		if err != nil {
			return err
		}
		for _, r := range runList {
			emit := func(typ string, data any) error {
				raw, _ := json.Marshal(data)
				return q.InsertRunEvent(ctx, query.InsertRunEventParams{TenantID: c.TenantID, ConversationID: c.ID, RunID: r.ID, Type: typ, Data: raw})
			}
			name := feishu.UnknownName
			if r.UserName != nil {
				name = *r.UserName
			}
			if err := emit("user", map[string]any{"text": r.Prompt, "name": name, "userId": r.UserID, "via": "feishu"}); err != nil {
				return err
			}
			texts, err := q.AssistantTexts(ctx, &r.ID)
			if err != nil {
				return err
			}
			for _, t := range texts {
				if t != "" {
					if err := emit("text", map[string]string{"delta": t}); err != nil {
						return err
					}
				}
			}
			end := map[string]any{}
			if r.Status == "failed" && (r.Error == nil || *r.Error != "unsupported message") {
				end["error"] = "这次没能完成"
			}
			if err := emit("run_end", end); err != nil {
				return err
			}
		}
	}
	return nil
}
