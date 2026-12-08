-- 非会话归属沙箱（如文件预览）在租户运行额度中占用的名额，释放或过期后回收；会话沙箱则通过 sandboxes 表行占额。
-- 暂停状态的沙箱同样占用服务端磁盘空间，因此除非管理员另行配置，默认最多保留 20 个。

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
