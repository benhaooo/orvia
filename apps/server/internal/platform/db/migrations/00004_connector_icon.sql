-- 管理员为连接器选择的图标图片链接；为 null 时回退显示模板默认图标。

-- +goose Up
ALTER TABLE connectors ADD COLUMN icon_url text;

-- +goose Down
ALTER TABLE connectors DROP COLUMN icon_url;
