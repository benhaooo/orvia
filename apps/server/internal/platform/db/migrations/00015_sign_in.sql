-- 非飞书登录支持：邮箱密码账号、标准 OIDC 身份提供商及租户级登录策略。
-- 管理员仅能通过首次初始化向导或由现有管理员授予产生，不再采用“首个登录者即管理员”的规则。

-- +goose Up
ALTER TABLE users ADD COLUMN email text;
-- PHC 格式的 argon2id 哈希（$argon2id$v=19$m=…,t=…,p=…$salt$hash）；为 null 表示未启用密码登录。
ALTER TABLE users ADD COLUMN password_hash text;
CREATE UNIQUE INDEX users_email ON users (tenant_id, lower(email)) WHERE email IS NOT NULL;

ALTER TABLE tenants ADD COLUMN member_password_login boolean NOT NULL DEFAULT true;
-- 仅当租户恰好配置了唯一一种 SSO 或 IM 登录方式时生效。
ALTER TABLE tenants ADD COLUMN sso_auto_redirect boolean NOT NULL DEFAULT false;

-- 管理台目前仅支持编辑单个 OIDC 提供商，但表结构与路由按多提供商设计。
-- 通过 OIDC 认证的用户会关联到 external_identities（provider 为 'oidc'，app_id 为本表 id，external_id 为 sub）。
CREATE TABLE identity_providers (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id uuid NOT NULL REFERENCES tenants(id),
  type text NOT NULL DEFAULT 'oidc',
  name text NOT NULL,
  issuer text NOT NULL,
  client_id text NOT NULL,
  -- 使用 SECRET_KEY 加密存储。
  client_secret text,
  scopes text NOT NULL DEFAULT 'openid profile email',
  enabled boolean NOT NULL DEFAULT false,
  -- 首次登录且无匹配账号时是否自动创建成员；关闭时仅允许已有成员登录。
  auto_create boolean NOT NULL DEFAULT true,
  -- 允许的邮箱域名（小写，空数组表示不限制），仅在自动创建新成员时校验。
  allowed_domains text[] NOT NULL DEFAULT '{}',
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);

-- 密码登录与初始化失败记录，用于跨网关节点限流；key 格式为 "email:<addr>" 或 "ip:<addr>"。
CREATE TABLE sign_in_failures (
  id bigserial PRIMARY KEY,
  key text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX sign_in_failures_key ON sign_in_failures (key, created_at);

-- +goose Down
DROP TABLE sign_in_failures;
DROP TABLE identity_providers;
ALTER TABLE tenants DROP COLUMN sso_auto_redirect;
ALTER TABLE tenants DROP COLUMN member_password_login;
DROP INDEX users_email;
ALTER TABLE users DROP COLUMN password_hash;
ALTER TABLE users DROP COLUMN email;
