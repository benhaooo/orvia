-- 用户在前一条消息仍在回复时连续发送的新消息会并入当前回复（status 记为 'merged'），不再单独触发各自回复。

-- +goose Up
ALTER TABLE runs ADD COLUMN merged_into uuid REFERENCES runs(id) ON DELETE SET NULL;

-- +goose Down
UPDATE runs SET status = 'succeeded' WHERE status = 'merged';
ALTER TABLE runs DROP COLUMN merged_into;
