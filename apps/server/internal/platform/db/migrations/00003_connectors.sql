-- +goose Up
CREATE TABLE connectors (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id uuid NOT NULL REFERENCES tenants(id),
  -- slug 作为模型可见工具名的前缀（slug__tool），创建后不可更改。
  slug text NOT NULL,
  name text NOT NULL,
  description text NOT NULL DEFAULT '',
  template text,
  url text NOT NULL,
  -- 传输协议：auto | streamable | sse
  transport text NOT NULL DEFAULT 'auto',
  -- 认证方式：none | shared | user_oauth | identity
  auth text NOT NULL DEFAULT 'none',
  -- 加密存储的 JSON：共享请求头、OAuth 客户端密钥或身份签名密钥。
  credential text,
  -- OAuth 端点与 client_id（通过自动发现、动态注册或手动填写获取）。
  oauth jsonb,
  instructions text NOT NULL DEFAULT '',
  timeout_seconds integer NOT NULL DEFAULT 60,
  -- 允许使用的范围：{"all":true} 或 {"all":false,"users":[…],"departments":[{"id","name"}]}。
  access jsonb NOT NULL DEFAULT '{"all":true}',
  enabled boolean NOT NULL DEFAULT true,
  -- 健康状态：unknown | ok | error
  status text NOT NULL DEFAULT 'unknown',
  status_detail text,
  checked_at timestamptz,
  -- 每日巡检借用谁的授权（用于员工个人授权的连接器）。
  checked_by uuid REFERENCES users(id),
  tools_changed boolean NOT NULL DEFAULT false,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX connectors_slug ON connectors (tenant_id, slug);

CREATE TABLE connector_tools (
  connector_id uuid NOT NULL REFERENCES connectors(id) ON DELETE CASCADE,
  -- MCP 服务端上的原始工具名。
  name text NOT NULL,
  -- 模型可见且 Agent 实际保存的工具名：slug__name。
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
