package setup

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"

	"orvia/internal/agent"
	"orvia/internal/persona"
	"orvia/internal/platform/crypto"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
	"orvia/internal/runs"
	"orvia/internal/tools"
)

// ErrWrongKey 表示 SECRET_KEY 不是首次启动时用的那一个，已存的凭据都无法解密。
var ErrWrongKey = errors.New("SECRET_KEY does not match this database; put back the key used at installation")

func checkKey(ctx context.Context, q *query.Queries, box *crypto.Box) error {
	want := hex.EncodeToString(box.Derive("secret-key-check"))
	got, err := q.SecretKeyCheck(ctx, want)
	if err != nil {
		return err
	}
	if got != want {
		return ErrWrongKey
	}
	return nil
}

// Wait 供单独部署的 worker 使用：它不执行迁移，等接入层把数据库准备好。
func Wait(ctx context.Context, pool *db.Pool, box *crypto.Box) error {
	for attempt := 1; ; attempt++ {
		done, err := db.Migrated(ctx, pool)
		if err == nil && done {
			err = checkKey(ctx, query.New(pool), box)
			if err == nil {
				return nil
			}
		}
		if errors.Is(err, db.ErrNewerSchema) || errors.Is(err, ErrWrongKey) {
			return err
		}
		if attempt == 1 {
			slog.Warn("waiting for the gateway to prepare the database", "err", err)
		}
		select {
		case <-time.After(min(time.Duration(attempt)*2*time.Second, 30*time.Second)):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// Prepare 由接入层在启动时执行：迁移数据库，核对密钥，全新安装时写入初始数据。
func Prepare(ctx context.Context, pool *db.Pool, box *crypto.Box) error {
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
		if err := checkKey(ctx, q, box); err != nil {
			return err
		}
		// 全新安装时建一个起步用的智能体；之后智能体完全由管理员维护。
		has, err := q.HasAgents(ctx)
		if err != nil || has {
			return err
		}
		look, _ := json.Marshal(persona.Default())
		a, err := q.CreateAgent(ctx, query.CreateAgentParams{
			Name: "办公助手", Description: "回答问题、帮忙办事",
			SystemPrompt: runs.DefaultSystemPrompt, MaxTurns: agent.DefaultMaxTurns, Persona: look,
		})
		if err != nil {
			return err
		}
		_, err = q.AddAgentTools(ctx, query.AddAgentToolsParams{AgentID: a.ID, Own: tools.Defaults(tools.General), External: []string{}})
		return err
	})
}
