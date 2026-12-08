-- +goose Up
CREATE TABLE skills (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  -- 取自 SKILL.md；若与内置技能同名则会覆盖内置版本。
  name text NOT NULL,
  description text NOT NULL,
  license text NOT NULL DEFAULT '',
  -- 技能来源：github | upload
  source text NOT NULL,
  -- 来源位置（owner/repo、GitHub/skills.sh 链接或上传文件名）、包内子目录路径及拉取时的 commit。
  source_url text NOT NULL DEFAULT '',
  path text NOT NULL DEFAULT '',
  ref text NOT NULL DEFAULT '',
  -- 技能目录的 tar.gz 压缩包。
  archive bytea NOT NULL,
  size int NOT NULL,
  files int NOT NULL,
  enabled boolean NOT NULL DEFAULT true,
  created_by uuid REFERENCES users(id) ON DELETE SET NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, name)
);

-- 租户禁用的内置技能名称列表。
ALTER TABLE sandbox_settings ADD COLUMN disabled_builtin text[] NOT NULL DEFAULT '{}';

-- 允许该 Agent 使用的技能列表；为 null 时表示可使用所有已启用技能。
ALTER TABLE agents ADD COLUMN skills jsonb;

-- 文件的网页预览分页图片，在首次打开预览时生成。
-- files.preview_pages：null = 尚未生成，0 = 无法预览。
ALTER TABLE files ADD COLUMN preview_pages int;
CREATE TABLE file_previews (
  file_id uuid NOT NULL REFERENCES files(id) ON DELETE CASCADE,
  page int NOT NULL,
  image bytea NOT NULL,
  PRIMARY KEY (file_id, page)
);

-- +goose Down
DROP TABLE file_previews;
ALTER TABLE files DROP COLUMN preview_pages;
ALTER TABLE agents DROP COLUMN skills;
ALTER TABLE sandbox_settings DROP COLUMN disabled_builtin;
DROP TABLE skills;
