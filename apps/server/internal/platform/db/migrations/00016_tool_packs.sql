-- 原生工具包：Orvia 内置实现的工具集（如飞书工具），按连接器统一管理。
-- 每个工具包对应 connectors 表中 kind 为工具包名称的一行，其工具在 connector_tools 中的 key 直接为裸工具名；meta 存放来自工具包代码（internal/platform/tooldesc）或 MCP 服务端 _meta 的工具描述。

-- +goose Up
ALTER TABLE connectors ADD COLUMN kind text NOT NULL DEFAULT 'mcp';
ALTER TABLE connector_tools ADD COLUMN meta jsonb NOT NULL DEFAULT '{}';
-- 保存到飞书原属于 computer 工具的能力，现拆分为独立工具，因此为已配备 computer 的 Agent 自动补齐该权限。
UPDATE agents SET tools = tools || '["save_to_feishu"]'::jsonb WHERE tools ? 'computer' AND NOT tools ? 'save_to_feishu';

-- +goose Down
ALTER TABLE connector_tools DROP COLUMN meta;
ALTER TABLE connectors DROP COLUMN kind;
