-- Sandbox specs and each agent's computer: the admin names the sandbox templates agents may use (specs), and an
-- agent may pick its own spec and network policy instead of the tenant's defaults.

-- +goose Up
-- The specs agents may pick: [{template, name, description}]. sandbox_settings.template is the default one.
ALTER TABLE sandbox_settings ADD COLUMN specs jsonb NOT NULL DEFAULT '[]';

-- The agent's computer: {spec, network, allowDomains}; null or empty fields follow the tenant's defaults.
ALTER TABLE agents ADD COLUMN computer jsonb;

-- What a sandbox was created with: its template and network policy. A run that needs another one replaces it.
ALTER TABLE sandboxes ADD COLUMN template text NOT NULL DEFAULT '';
ALTER TABLE sandboxes ADD COLUMN network text NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE sandboxes DROP COLUMN network;
ALTER TABLE sandboxes DROP COLUMN template;
ALTER TABLE agents DROP COLUMN computer;
ALTER TABLE sandbox_settings DROP COLUMN specs;
