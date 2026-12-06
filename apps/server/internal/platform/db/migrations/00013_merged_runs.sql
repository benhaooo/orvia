-- Messages someone sends while their earlier one is still being answered are taken into that reply (status
-- 'merged'), instead of each getting a reply of its own.

-- +goose Up
ALTER TABLE runs ADD COLUMN merged_into uuid REFERENCES runs(id) ON DELETE SET NULL;

-- +goose Down
UPDATE runs SET status = 'succeeded' WHERE status = 'merged';
ALTER TABLE runs DROP COLUMN merged_into;
