-- Connectors: MCP servers the company connects, the tools each offers (as last fetched, with the admin's settings),
-- and employees' own authorizations to them.

-- +goose Up
CREATE TABLE connectors (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id uuid NOT NULL REFERENCES tenants(id),
  -- slug prefixes tool names the model sees (slug__tool); fixed once created.
  slug text NOT NULL,
  name text NOT NULL,
  description text NOT NULL DEFAULT '',
  template text,
  url text NOT NULL,
  -- auto | streamable | sse
  transport text NOT NULL DEFAULT 'auto',
  -- none | shared | user_oauth | identity
  auth text NOT NULL DEFAULT 'none',
  -- Encrypted JSON: the shared header, the OAuth client secret, or the identity signing key.
  credential text,
  -- OAuth endpoints and client id (discovered, registered or entered).
  oauth jsonb,
  instructions text NOT NULL DEFAULT '',
  timeout_seconds integer NOT NULL DEFAULT 60,
  -- Who may use it: {"all":true} or {"all":false,"users":[…],"departments":[{"id","name"}]}.
  access jsonb NOT NULL DEFAULT '{"all":true}',
  enabled boolean NOT NULL DEFAULT true,
  -- unknown | ok | error
  status text NOT NULL DEFAULT 'unknown',
  status_detail text,
  checked_at timestamptz,
  -- Whose authorization the daily check uses (employee-authorized connectors).
  checked_by uuid REFERENCES users(id),
  tools_changed boolean NOT NULL DEFAULT false,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX connectors_slug ON connectors (tenant_id, slug);

CREATE TABLE connector_tools (
  connector_id uuid NOT NULL REFERENCES connectors(id) ON DELETE CASCADE,
  -- The tool's name on the MCP server.
  name text NOT NULL,
  -- The name the model sees and agents store: slug__name.
  key text NOT NULL,
  title text NOT NULL DEFAULT '',
  description text NOT NULL DEFAULT '',
  input_schema jsonb NOT NULL DEFAULT '{"type":"object"}',
  read_only boolean NOT NULL DEFAULT false,
  destructive boolean NOT NULL DEFAULT false,
  label text NOT NULL,
  note text NOT NULL DEFAULT '',
  enabled boolean NOT NULL DEFAULT false,
  confirm boolean NOT NULL DEFAULT true,
  is_new boolean NOT NULL DEFAULT true,
  removed_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (connector_id, name)
);
CREATE INDEX connector_tools_key ON connector_tools (key);

CREATE TABLE connector_tokens (
  connector_id uuid NOT NULL REFERENCES connectors(id) ON DELETE CASCADE,
  user_id uuid NOT NULL REFERENCES users(id),
  tenant_id uuid NOT NULL REFERENCES tenants(id),
  access_token text NOT NULL,
  refresh_token text,
  expires_at timestamptz,
  scope text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (connector_id, user_id)
);
CREATE INDEX connector_tokens_user ON connector_tokens (user_id);

-- +goose Down
DROP TABLE connector_tokens;
DROP TABLE connector_tools;
DROP TABLE connectors;
