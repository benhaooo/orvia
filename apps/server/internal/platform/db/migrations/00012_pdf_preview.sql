-- 预览改为单文件一份 PDF（支持浏览器内选词复制），取代原先的逐页图片；PDF 文件自身即可预览，无需重复存储。
-- files.has_preview：null = 尚未生成，false = 无法预览。旧版图片预览直接清理，后续打开文件时按需重建。

-- +goose Up
DROP TABLE file_previews;
ALTER TABLE files DROP COLUMN preview_pages;
ALTER TABLE files ADD COLUMN has_preview boolean;
CREATE TABLE file_previews (
  file_id uuid PRIMARY KEY REFERENCES files(id) ON DELETE CASCADE,
  pdf bytea NOT NULL
);

-- +goose Down
DROP TABLE file_previews;
ALTER TABLE files DROP COLUMN has_preview;
ALTER TABLE files ADD COLUMN preview_pages int;
CREATE TABLE file_previews (
  file_id uuid NOT NULL REFERENCES files(id) ON DELETE CASCADE,
  page int NOT NULL,
  image bytea NOT NULL,
  PRIMARY KEY (file_id, page)
);
