-- Sign-in without Feishu: email + password accounts, standard OIDC identity providers, and per-tenant sign-in
-- settings. Admins come only from the first-run setup (or another admin), never from "first to sign in".

-- +goose Up
ALTER TABLE users ADD COLUMN email text;
-- argon2id in PHC form ($argon2id$v=19$m=…,t=…,p=…$salt$hash); null means no password sign-in.
ALTER TABLE users ADD COLUMN password_hash text;
CREATE UNIQUE INDEX users_email ON users (tenant_id, lower(email)) WHERE email IS NOT NULL;

ALTER TABLE tenants ADD COLUMN member_password_login boolean NOT NULL DEFAULT true;
-- Only takes effect when exactly one SSO / IM sign-in is available.
ALTER TABLE tenants ADD COLUMN sso_auto_redirect boolean NOT NULL DEFAULT false;

-- The console edits one OIDC provider for now; the table and routes take any number.
-- Users found here are linked in external_identities with provider 'oidc', app_id = this id, external_id = sub.
CREATE TABLE identity_providers (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id uuid NOT NULL REFERENCES tenants(id),
  type text NOT NULL DEFAULT 'oidc',
  name text NOT NULL,
  issuer text NOT NULL,
  client_id text NOT NULL,
  -- Encrypted with SECRET_KEY.
  client_secret text,
  scopes text NOT NULL DEFAULT 'openid profile email',
  enabled boolean NOT NULL DEFAULT false,
  -- Create a member on first sign-in when no account matches; off means only existing members get in.
  auto_create boolean NOT NULL DEFAULT true,
  -- Lower-case domains; empty means any. Only checked when creating a member.
  allowed_domains text[] NOT NULL DEFAULT '{}',
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);

-- Failed password and setup attempts, for throttling across gateways. key is "email:<addr>" or "ip:<addr>".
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
