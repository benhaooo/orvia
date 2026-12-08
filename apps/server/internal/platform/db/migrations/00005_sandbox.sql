-- +goose Up
CREATE TABLE sandbox_settings (
  tenant_id uuid PRIMARY KEY REFERENCES tenants(id) ON DELETE CASCADE,
  enabled boolean NOT NULL DEFAULT false,
  -- 兼容 E2B 的控制面 API、访问沙箱内 envd 的代理地址、路由域名及默认模板。
  api_url text NOT NULL DEFAULT '',
  api_key text,
  proxy_url text NOT NULL DEFAULT '',
  domain text NOT NULL DEFAULT '',
  template text NOT NULL DEFAULT '',
  -- 网络策略：open | allowlist | closed
  network text NOT NULL DEFAULT 'open',
  allow_domains text[] NOT NULL DEFAULT '{}',
  max_running int NOT NULL DEFAULT 2,
  idle_minutes int NOT NULL DEFAULT 10,
  -- 沙箱闲置超过该天数即销毁；最多保留 max_paused 个暂停状态的沙箱（0 表示不限制）。
  keep_days int NOT NULL DEFAULT 7,
  max_paused int NOT NULL DEFAULT 0,
  -- 附件与交付文件在最后一次使用后保留的天数，到期后删除。
  file_days int NOT NULL DEFAULT 90,
  updated_at timestamptz NOT NULL DEFAULT now()
);

-- 每个会话对应的沙箱。已销毁的沙箱会保留记录（标记 killed_at），直到被新沙箱替换。
CREATE TABLE sandboxes (
  conversation_id uuid PRIMARY KEY REFERENCES conversations(id) ON DELETE CASCADE,
  tenant_id uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  sandbox_id text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  last_used_at timestamptz NOT NULL DEFAULT now(),
  killed_at timestamptz
);
CREATE INDEX sandboxes_live ON sandboxes (tenant_id, last_used_at) WHERE killed_at IS NULL;

-- Orvia 持久化保存的文件：用户上传的附件（input）及 Agent 在 outputs/ 中生成的文件（output）；同一路径每次变更生成新版本。
CREATE TABLE files (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  conversation_id uuid NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
  run_id uuid REFERENCES runs(id) ON DELETE SET NULL,
  user_id uuid REFERENCES users(id) ON DELETE SET NULL,
  -- 文件来源：input | output
  source text NOT NULL,
  -- 相对于沙箱 /workspace 的路径，例如 outputs/周报.pptx。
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
