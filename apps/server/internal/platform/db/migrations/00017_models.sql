-- 模型服务和模型由管理员在后台维护。密钥属于模型服务，只发给该服务的 base_url；智能体只引用模型。

-- +goose Up
CREATE TABLE model_services (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id uuid NOT NULL REFERENCES tenants(id),
  name text NOT NULL,
  -- 预设标识（internal/models/catalog.go）：deepseek | openai | anthropic | google | qwen | doubao | custom。决定各家接口的特殊处理。
  provider text NOT NULL,
  -- 接口协议：openai | anthropic | google
  api text NOT NULL,
  base_url text NOT NULL,
  -- crypto.Box 加密的密钥。null 表示该服务不需要密钥。
  credential text,
  enabled boolean NOT NULL DEFAULT true,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, name)
);

CREATE TABLE models (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id uuid NOT NULL REFERENCES tenants(id),
  service_id uuid NOT NULL REFERENCES model_services(id) ON DELETE RESTRICT,
  name text NOT NULL,
  -- 发给服务商的模型名。
  model text NOT NULL,
  vision boolean NOT NULL DEFAULT false,
  -- 以下三项为 null 时分别按 128000、200000、8192 token。
  context_window integer,
  compact_limit integer,
  max_output integer,
  -- 单价，美元 / 百万 token：{"input","output","cacheRead","cacheWrite"}。null 表示不计费用。
  price jsonb,
  is_default boolean NOT NULL DEFAULT false,
  enabled boolean NOT NULL DEFAULT true,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (service_id, model)
);
CREATE UNIQUE INDEX models_one_default ON models (tenant_id) WHERE is_default;

ALTER TABLE agents DROP COLUMN model;
-- null 表示使用默认模型。
ALTER TABLE agents ADD COLUMN model_id uuid REFERENCES models(id) ON DELETE RESTRICT;

-- +goose Down
ALTER TABLE agents DROP COLUMN model_id;
ALTER TABLE agents ADD COLUMN model jsonb;
DROP TABLE models;
DROP TABLE model_services;
