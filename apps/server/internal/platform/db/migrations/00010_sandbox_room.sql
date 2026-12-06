-- Places claimed under a tenant's running limit by sandboxes that belong to no conversation (file previews), until
-- they are given back or expire. Conversation sandboxes claim theirs with their row in sandboxes.
-- At most 20 sandboxes are kept paused unless an admin says otherwise: paused ones still take disk on the service.

-- +goose Up
CREATE TABLE sandbox_ephemeral (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  expires_at timestamptz NOT NULL
);
CREATE INDEX sandbox_ephemeral_tenant ON sandbox_ephemeral (tenant_id, expires_at);
ALTER TABLE sandbox_settings ALTER COLUMN max_paused SET DEFAULT 20;

-- +goose Down
ALTER TABLE sandbox_settings ALTER COLUMN max_paused SET DEFAULT 0;
DROP TABLE sandbox_ephemeral;
