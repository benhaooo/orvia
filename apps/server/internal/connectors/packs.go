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

// AuthPlatform 表示内置工具包通过员工已绑定的平台账号代为执行（如飞书令牌随飞书登录态存储，不存放在 connector_tokens）。
const AuthPlatform = "platform"

// IsPack 判断是否为 Orvia 内置实现的工具包（无外部 MCP 服务端）。
func IsPack(c *query.Connector) bool { return c.Kind != "mcp" }

// reserved 保留内置工具包的 slug，防止新建 MCP 连接器时占用同名标识。
var reserved = map[string]bool{feishu.PackSlug: true}

// saveToDriveSchema 仅用于同步工具包元数据落库，save_to_feishu 的实际工具实例由 sandbox 包构建。
var saveToDriveSchema = json.RawMessage(`{"type":"object","properties":{"paths":{"type":"array","items":{"type":"string"},"description":"outputs/ 里的文件路径"}},"required":["paths"]}`)

// SyncPacks 为所有已接入飞书的租户同步飞书工具包及其最新工具定义；在 gateway 启动和飞书配置变更时执行。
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
			c, err = q.CreatePackConnector(ctx, query.CreatePackConnectorParams{
				TenantID: tenantID, Slug: feishu.PackSlug, Name: feishu.PackName,
				Description: "飞书的文档、群聊、消息和云空间，以员工本人的飞书身份使用。", Template: &template,
				Instructions: feishu.PackInstructions, Kind: feishu.PackKind,
			})
			if db.NoRows(err) {
				return nil // 并发的另一个 gateway 实例已先行创建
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
			if err := q.UpsertPackTool(ctx, query.UpsertPackToolParams{
				ConnectorID: c.ID, Name: t.Name, Label: t.Label, Description: description,
				InputSchema: schema, ReadOnly: t.ReadOnly, Confirm: t.Confirms, Meta: meta,
			}); err != nil {
				return err
			}
		}
		if _, err := q.RemoveMissingConnectorTools(ctx, query.RemoveMissingConnectorToolsParams{ConnectorID: c.ID, Names: names}); err != nil {
			return err
		}
		if !created {
			return nil
		}
		// 首次接入飞书时，若首个智能体尚未配置任何飞书工具，则自动为其启用只读类飞书工具。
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
