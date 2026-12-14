-- name: InsertFile :one
insert into files (tenant_id, conversation_id, run_id, user_id, source, path, version, name, mime_type, size, sha256,
  delivered, content)
values (@tenant_id, @conversation_id, sqlc.narg('run_id'), sqlc.narg('user_id'), @source, @path,
  coalesce((select max(f.version) from files f where f.conversation_id = @conversation_id and f.path = @path), 0) + 1,
  @name, @mime_type, @size, @sha256, @delivered, @content)
returning id, version, created_at;

-- name: LatestFile :one
select id, run_id, version, sha256, size, delivered, created_at from files where conversation_id = $1 and path = $2
order by version desc limit 1;

-- name: LatestFileContent :one
select content from files where conversation_id = $1 and path = $2 order by version desc limit 1;

-- name: DeliverRunFiles :execrows
update files set delivered = true, last_used_at = now()
where tenant_id = @tenant_id and conversation_id = @conversation_id and run_id = @run_id
and source = 'output' and not delivered and id = any(@ids::uuid[]);

-- name: ConversationFiles :many
select id, run_id, source, path, version, name, mime_type, size, delivered, created_at from files
where conversation_id = $1 order by path, version desc;

-- name: LatestFiles :many
select distinct on (path) id, path, content from files where conversation_id = $1 order by path, version desc;

-- name: FileContent :one
select f.id, f.conversation_id, f.name, f.mime_type, f.size, f.content from files f where f.id = $1 and f.tenant_id = $2;

-- name: TouchFile :exec
update files set last_used_at = now() where id = $1;

-- name: DeleteExpiredFiles :execrows
delete from files where tenant_id = @tenant_id and last_used_at < now() - make_interval(days => @days::int);

-- name: TenantFileStats :one
select count(*)::int as files, coalesce(sum(size), 0)::bigint as bytes from files where tenant_id = $1;

-- name: InputFiles :many
select id, name, size, path from files
where conversation_id = @conversation_id and source = 'input' and id = any(@ids::uuid[]);

-- name: PreviewFile :one
select id, conversation_id, name, mime_type, size, has_preview from files where id = $1 and tenant_id = $2;

-- name: PreviewSource :one
select name, size, has_preview, content from files where id = $1 and tenant_id = $2;

-- name: OriginalContent :one
select mime_type, content from files where id = $1 and tenant_id = $2;

-- name: SavePreview :exec
with saved as (
  insert into file_previews (file_id, tenant_id, content_type, body) values (@file_id, @tenant_id, @content_type, @body)
  on conflict (file_id) do update set content_type = excluded.content_type, body = excluded.body
)
update files f set has_preview = true where f.id = @file_id and f.tenant_id = @tenant_id;

-- name: SetNoPreview :exec
update files set has_preview = false where id = $1 and tenant_id = $2;

-- name: StoredPreview :one
select content_type, body from file_previews where file_id = $1 and tenant_id = $2;
