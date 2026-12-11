-- 连接器不再有可用范围：管理员把工具配给智能体，能和这个智能体对话的人都能用。以后需要时按 Orvia 自己的分组重新设计，不再按飞书部门。

-- +goose Up
ALTER TABLE connectors DROP COLUMN access;

-- +goose Down
ALTER TABLE connectors ADD COLUMN access jsonb NOT NULL DEFAULT '{"all":true}';
