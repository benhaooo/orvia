-- Previews are one PDF per file, shown in the browser with selectable text, instead of an image per page. A PDF is
-- its own preview and is not stored again. files.has_preview: null = not made yet, false = cannot be previewed.
-- Previews made as images are dropped; they are made again when a file is opened.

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
