-- name: ToolSettings :many
select * from tool_settings;

-- name: SaveToolSetting :exec
-- 为 null 的字段不改。还没有这一行时，其余字段用默认值：开着、没有补充说明。
insert into tool_settings as t (tool, enabled, note)
values (@tool, coalesce(sqlc.narg('enabled')::bool, true), coalesce(sqlc.narg('note')::text, ''))
on conflict (tool) do update set enabled = coalesce(sqlc.narg('enabled')::bool, t.enabled), note = coalesce(sqlc.narg('note')::text, t.note);
