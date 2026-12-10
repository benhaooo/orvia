-- 预览内容按预览方式生成（internal/files）：Office 文件存 LibreOffice 转出的 PDF，xlsx 存解析出的表格 JSON（结构见 internal/files/preview_sheet.go）。
-- PDF、图片、文本直接显示原文件，不在这里存。行随 files 级联删除，不需要单独清理。
-- 旧表只能存 PDF，直接重建；files.has_preview 一并清空，打开时按新方式重新生成。

-- +goose Up
DROP TABLE file_previews;
CREATE TABLE file_previews (
  file_id uuid PRIMARY KEY REFERENCES files(id) ON DELETE CASCADE,
  tenant_id uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  -- application/pdf 或 application/json
  content_type text NOT NULL,
  body bytea NOT NULL
);
UPDATE files SET has_preview = NULL;

-- +goose Down
DROP TABLE file_previews;
CREATE TABLE file_previews (
  file_id uuid PRIMARY KEY REFERENCES files(id) ON DELETE CASCADE,
  pdf bytea NOT NULL
);
UPDATE files SET has_preview = NULL;
