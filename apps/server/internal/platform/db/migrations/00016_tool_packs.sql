-- Native tool packs: tools Orvia implements itself (Feishu's), managed like a connector's. A pack is a connectors row
-- with kind = its name; its tools are connector_tools whose key is the bare tool name. meta is the tool description
-- (internal/platform/tooldesc) from the pack's code or the MCP server's _meta.

-- +goose Up
ALTER TABLE connectors ADD COLUMN kind text NOT NULL DEFAULT 'mcp';
ALTER TABLE connector_tools ADD COLUMN meta jsonb NOT NULL DEFAULT '{}';
-- Saving to Feishu was part of the computer; it is a tool of its own now, so agents with a computer keep it.
UPDATE agents SET tools = tools || '["save_to_feishu"]'::jsonb WHERE tools ? 'computer' AND NOT tools ? 'save_to_feishu';

-- +goose Down
ALTER TABLE connector_tools DROP COLUMN meta;
ALTER TABLE connectors DROP COLUMN kind;
