-- A connector's icon as a picture link chosen by the admin. Null shows the template's icon.

-- +goose Up
ALTER TABLE connectors ADD COLUMN icon_url text;

-- +goose Down
ALTER TABLE connectors DROP COLUMN icon_url;
