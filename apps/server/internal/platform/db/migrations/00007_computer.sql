-- +goose Up
-- 可供 Agent 选择的算力规格列表：[{template, name, description}]；未指定时默认使用 sandbox_settings.template。
ALTER TABLE sandbox_settings ADD COLUMN specs jsonb NOT NULL DEFAULT '[]';

-- Agent 的运行环境配置：{spec, network, allowDomains}；字段为空或为 null 时沿用租户默认配置。
ALTER TABLE agents ADD COLUMN computer jsonb;

-- 记录沙箱创建时使用的模板与网络策略；若后续运行需要不同配置，则会销毁并重建沙箱。
ALTER TABLE sandboxes ADD COLUMN template text NOT NULL DEFAULT '';
ALTER TABLE sandboxes ADD COLUMN network text NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE sandboxes DROP COLUMN network;
ALTER TABLE sandboxes DROP COLUMN template;
ALTER TABLE agents DROP COLUMN computer;
ALTER TABLE sandbox_settings DROP COLUMN specs;
