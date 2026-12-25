-- name: ToolSettings :many
select * from tool_settings;

-- name: SaveToolSetting :exec
insert into tool_settings (tool, enabled, note) values (@tool, @enabled, @note)
on conflict (tool) do update set enabled = excluded.enabled, note = excluded.note;
