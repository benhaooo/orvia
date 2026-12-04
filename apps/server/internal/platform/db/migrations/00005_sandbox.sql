-- Sandboxes: a computer per conversation where the agent runs commands and makes files, and the file library that
-- keeps employees' attachments and the files delivered to them.

-- +goose Up
-- The sandbox service and the rules for using it, per tenant.
CREATE TABLE sandbox_settings (
  tenant_id uuid PRIMARY KEY REFERENCES tenants(id) ON DELETE CASCADE,
  enabled boolean NOT NULL DEFAULT false,
  -- E2B-compatible control API, the proxy that reaches envd inside sandboxes, its routing domain, and the template.
  api_url text NOT NULL DEFAULT '',
  api_key text,
  proxy_url text NOT NULL DEFAULT '',
  domain text NOT NULL DEFAULT '',
  template text NOT NULL DEFAULT '',
  -- open | allowlist | closed
  network text NOT NULL DEFAULT 'open',
  allow_domains text[] NOT NULL DEFAULT '{}',
  max_running int NOT NULL DEFAULT 2,
  idle_minutes int NOT NULL DEFAULT 10,
  -- A sandbox unused this long is destroyed; at most max_paused are kept paused (0 = no limit).
  keep_days int NOT NULL DEFAULT 7,
  max_paused int NOT NULL DEFAULT 0,
  -- Attachments and delivered files are deleted this long after they were last used.
  file_days int NOT NULL DEFAULT 90,
  updated_at timestamptz NOT NULL DEFAULT now()
);

-- The sandbox of each conversation. A destroyed one keeps its row (killed_at) until the next sandbox replaces it.
CREATE TABLE sandboxes (
  conversation_id uuid PRIMARY KEY REFERENCES conversations(id) ON DELETE CASCADE,
  tenant_id uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  sandbox_id text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  last_used_at timestamptz NOT NULL DEFAULT now(),
  killed_at timestamptz
);
CREATE INDEX sandboxes_live ON sandboxes (tenant_id, last_used_at) WHERE killed_at IS NULL;

-- Files kept by Orvia: attachments (input) and what the agent made in outputs/ (output). Each change of a path is
-- a new version.
CREATE TABLE files (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  conversation_id uuid NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
  run_id uuid REFERENCES runs(id) ON DELETE SET NULL,
  user_id uuid REFERENCES users(id) ON DELETE SET NULL,
  -- input | output
  source text NOT NULL,
  -- Relative to the sandbox's /workspace, e.g. outputs/周报.pptx.
  path text NOT NULL,
  version int NOT NULL,
  name text NOT NULL,
  mime_type text NOT NULL,
  size bigint NOT NULL,
  sha256 text NOT NULL,
  delivered boolean NOT NULL DEFAULT false,
  content bytea NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  last_used_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (conversation_id, path, version)
);
CREATE INDEX files_expiry ON files (tenant_id, last_used_at);

-- +goose Down
DROP TABLE files;
DROP TABLE sandboxes;
DROP TABLE sandbox_settings;
