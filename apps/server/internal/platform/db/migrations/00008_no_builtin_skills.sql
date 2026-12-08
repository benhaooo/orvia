-- 技能改为完全由管理员安装（推荐技能支持一键安装），不再内置默认技能，因此移除禁用列表字段。

-- +goose Up
ALTER TABLE sandbox_settings DROP COLUMN disabled_builtin;

-- +goose Down
ALTER TABLE sandbox_settings ADD COLUMN disabled_builtin text[] NOT NULL DEFAULT '{}';
