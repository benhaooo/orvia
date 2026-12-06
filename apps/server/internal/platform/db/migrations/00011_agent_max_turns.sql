-- How many model calls one reply of an agent may make. Agents that work on the computer kept their 60; the others
-- had 30.

-- +goose Up
ALTER TABLE agents ADD COLUMN max_turns integer NOT NULL DEFAULT 60;
UPDATE agents SET max_turns = 30 WHERE NOT tools ? 'computer';

-- +goose Down
ALTER TABLE agents DROP COLUMN max_turns;
