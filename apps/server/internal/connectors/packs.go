package connectors

import (
	"context"
	"encoding/json"
	"log/slog"
	"slices"

	"github.com/jackc/pgx/v5"

	"orvia/internal/feishu"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
	"orvia/internal/tools"
)

// AuthPlatform: a native pack acts as the employee through the platform account they linked (Feishu's tokens live
// with the Feishu login, not in connector_tokens).
const AuthPlatform = "platform"

// IsPack: a connector whose tools Orvia implements itself; it has no server to connect to.
func IsPack(c *query.Connector) bool { return c.Kind != "mcp" }

// reserved slugs belong to packs, so no MCP connector takes their name.
var reserved = map[string]bool{feishu.PackSlug: true}

// saveToDriveSchema: save_to_feishu is built by the sandbox package; its parameters are repeated here for the record.
var saveToDriveSchema = json.RawMessage(`{"type":"object","properties":{"paths":{"type":"array","items":{"type":"string"},"description":"outputs/ 里的文件路径"}},"required":["paths"]}`)

// SyncPacks gives every tenant that connected Feishu the Feishu pack, with its tools as the code describes them now.
// Runs at gateway start and whenever the Feishu configuration changes.
func (s *Service) SyncPacks(ctx context.Context) {
	tenants, err := s.q.PackTenants(ctx, "feishu")
	if err != nil {
		slog.Warn("tool packs", "err", err)
		return
	}
	for _, t := range tenants {
		if err := s.syncFeishuPack(ctx, t); err != nil {
			slog.Warn("sync the Feishu tool pack", "tenant", t, "err", err)
		}
	}
}

func (s *Service) syncFeishuPack(ctx context.Context, tenantID string) error {
	return db.Tx(ctx, s.pool, func(tx pgx.Tx) error {
		q := query.New(tx)
		c, err := q.PackConnectorRow(ctx, query.PackConnectorRowParams{TenantID: tenantID, Kind: feishu.PackKind})
		created := false
		if db.NoRows(err) {
			template := feishu.PackKind
			c, err = q.CreatePackConnector(ctx, query.CreatePackConnectorParams{TenantID: tenantID, Slug: feishu.PackSlug, Name: feishu.PackName,
				Description: "飞书的文档、群聊、消息和云空间，以员工本人的飞书身份使用。", Template: &template,
				Instructions: feishu.PackInstructions, Kind: feishu.PackKind})
			if db.NoRows(err) {
				return nil // another gateway created it a moment ago
			}
			created = true
		}
		if err != nil {
			return err
		}
		names := make([]string, 0, len(feishu.Pack))
		for _, t := range feishu.Pack {
			names = append(names, t.Name)
			schema := saveToDriveSchema
			description := t.Description
			if built := tools.BuildPack(t.Name, &tools.Context{}, &tools.Deps{}); built != nil {
				schema, _ = json.Marshal(built.Parameters)
			}
			meta, _ := json.Marshal(t.Desc)
			if err := q.UpsertPackTool(ctx, query.UpsertPackToolParams{ConnectorID: c.ID, Name: t.Name, Label: t.Label, Description: description,
				InputSchema: schema, ReadOnly: t.ReadOnly, Confirm: t.Confirms, Meta: meta}); err != nil {
				return err
			}
		}
		if _, err := q.RemoveMissingConnectorTools(ctx, query.RemoveMissingConnectorToolsParams{ConnectorID: c.ID, Names: names}); err != nil {
			return err
		}
		if !created {
			return nil
		}
		// The first agent gets Feishu's reading tools when Feishu is connected, unless it already picked some.
		first, err := q.FirstAgent(ctx, tenantID)
		if db.NoRows(err) {
			return nil
		}
		if err != nil {
			return err
		}
		agent, err := q.AgentByID(ctx, first.ID)
		if err != nil {
			return err
		}
		var has []string
		_ = json.Unmarshal(agent.Tools, &has)
		for _, n := range names {
			if slices.Contains(has, n) {
				return nil
			}
		}
		add := []string{}
		for _, t := range feishu.Pack {
			if t.ReadOnly {
				add = append(add, t.Name)
			}
		}
		return q.AddToolsToAgent(ctx, query.AddToolsToAgentParams{ID: first.ID, Names: add})
	})
}
