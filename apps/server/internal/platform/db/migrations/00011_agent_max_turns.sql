-- Agent 单次回复允许的最大模型调用轮数；配备电脑（computer）工具的 Agent 保持 60 轮，其余为 30 轮。

-- +goose Up
ALTER TABLE agents ADD COLUMN max_turns integer NOT NULL DEFAULT 60;
UPDATE agents SET max_turns = 30 WHERE NOT tools ? 'computer';

-- +goose Down
ALTER TABLE agents DROP COLUMN max_turns;
