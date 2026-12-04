-- Skills are only what admins install (recommended ones are one click away); the built-in skills and their
-- switch-off list are gone.

-- +goose Up
ALTER TABLE sandbox_settings DROP COLUMN disabled_builtin;

-- +goose Down
ALTER TABLE sandbox_settings ADD COLUMN disabled_builtin text[] NOT NULL DEFAULT '{}';
