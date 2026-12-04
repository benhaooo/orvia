-- Skills an admin installs for the agents' computer (Agent Skills: a folder with SKILL.md), which skills each agent
-- may use, and page previews of files.

-- +goose Up
CREATE TABLE skills (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  -- From SKILL.md; a skill named like a built-in one replaces it.
  name text NOT NULL,
  description text NOT NULL,
  license text NOT NULL DEFAULT '',
  -- github | upload
  source text NOT NULL,
  -- Where it came from (owner/repo, a GitHub or skills.sh link, or the uploaded file's name), the folder inside it,
  -- and the commit it was taken at.
  source_url text NOT NULL DEFAULT '',
  path text NOT NULL DEFAULT '',
  ref text NOT NULL DEFAULT '',
  -- The skill folder, tar.gz.
  archive bytea NOT NULL,
  size int NOT NULL,
  files int NOT NULL,
  enabled boolean NOT NULL DEFAULT true,
  created_by uuid REFERENCES users(id) ON DELETE SET NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, name)
);

-- Built-in skills the tenant switched off.
ALTER TABLE sandbox_settings ADD COLUMN disabled_builtin text[] NOT NULL DEFAULT '{}';

-- The skills an agent may use; null means every enabled skill.
ALTER TABLE agents ADD COLUMN skills jsonb;

-- Page images of a file for previewing it on the web, made the first time someone opens the preview.
-- files.preview_pages: null = not made yet, 0 = cannot be previewed.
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
