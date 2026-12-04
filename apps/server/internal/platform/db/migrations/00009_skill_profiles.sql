-- How a skill is shown to people: a Chinese name, what it does, its group and icon, and things employees might ask
-- for. The model writes it after the skill is installed (recommended skills come with theirs); admins can edit it.
-- Null until it is written.

-- +goose Up
ALTER TABLE skills ADD COLUMN profile jsonb;

-- +goose Down
ALTER TABLE skills DROP COLUMN profile;
