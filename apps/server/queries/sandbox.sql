-- Sandboxes, their settings and the file library.

-- name: SandboxSettings :one
select * from sandbox_settings where tenant_id = $1;

-- name: UpsertSandboxSettings :one
-- The template (the default spec) is set here only on the first save; SetSandboxSpecs changes it.
insert into sandbox_settings (tenant_id, enabled, api_url, api_key, proxy_url, domain, template, network, allow_domains,
  max_running, idle_minutes, keep_days, max_paused, file_days, updated_at)
values (@tenant_id, @enabled, @api_url, sqlc.narg('api_key'), @proxy_url, @domain, @template, @network, @allow_domains,
  @max_running, @idle_minutes, @keep_days, @max_paused, @file_days, now())
on conflict (tenant_id) do update set enabled = excluded.enabled, api_url = excluded.api_url, api_key = excluded.api_key,
  proxy_url = excluded.proxy_url, domain = excluded.domain, network = excluded.network,
  allow_domains = excluded.allow_domains, max_running = excluded.max_running, idle_minutes = excluded.idle_minutes,
  keep_days = excluded.keep_days, max_paused = excluded.max_paused, file_days = excluded.file_days, updated_at = now()
returning *;

-- name: SetSandboxSpecs :execrows
-- The settings row must exist (the service saves the current settings first).
update sandbox_settings set specs = @specs, template = @template, updated_at = now() where tenant_id = @tenant_id;

-- name: SandboxTenants :many
-- Tenants with sandboxes not yet destroyed or files kept: what the cleanup goes through, whether or not they ever
-- saved sandbox settings (and also after they switched the sandbox off).
select tenant_id from sandboxes where killed_at is null
union
select distinct tenant_id from files;

-- name: ConversationSandbox :one
select * from sandboxes where conversation_id = $1;

-- name: SaveSandbox :exec
insert into sandboxes (conversation_id, tenant_id, sandbox_id, template, network) values ($1, $2, $3, $4, $5)
on conflict (conversation_id) do update set sandbox_id = excluded.sandbox_id, template = excluded.template,
  network = excluded.network, created_at = now(), last_used_at = now(), killed_at = null;

-- name: TouchSandbox :exec
update sandboxes set last_used_at = now() where conversation_id = $1;

-- name: KillSandboxRow :exec
update sandboxes set killed_at = now() where conversation_id = $1;

-- name: ActiveSandboxes :one
-- Sandboxes likely running (used within the idle window), other than this conversation's.
select count(*)::int from sandboxes
where tenant_id = @tenant_id and killed_at is null and conversation_id <> @conversation_id
  and last_used_at > now() - make_interval(mins => @idle_minutes::int);

-- name: LiveSandboxes :many
-- With who they belong to, for the admin console.
select s.*, c.kind, c.title, c.deleted_at as conversation_deleted_at,
  coalesce((select u.name from runs r join users u on u.id = r.user_id where r.conversation_id = s.conversation_id
   order by r.created_at desc limit 1), '')::text as last_user
from sandboxes s join conversations c on c.id = s.conversation_id
where s.tenant_id = $1 and s.killed_at is null order by s.last_used_at desc;

-- name: SandboxesToKill :many
-- Unused past keep_days, beyond the paused limit (oldest first), or whose conversation was deleted.
select s.conversation_id, s.sandbox_id from sandboxes s join conversations c on c.id = s.conversation_id
where s.tenant_id = @tenant_id and s.killed_at is null and (
  c.deleted_at is not null
  or s.last_used_at < now() - make_interval(days => @keep_days::int)
  or (@max_paused::int > 0 and s.last_used_at < now() - make_interval(mins => @idle_minutes::int) and s.conversation_id in (
    select p.conversation_id from sandboxes p where p.tenant_id = @tenant_id and p.killed_at is null
      and p.last_used_at < now() - make_interval(mins => @idle_minutes::int)
    order by p.last_used_at desc offset @max_paused::int)));

-- name: InsertFile :one
insert into files (tenant_id, conversation_id, run_id, user_id, source, path, version, name, mime_type, size, sha256,
  delivered, content)
values (@tenant_id, @conversation_id, sqlc.narg('run_id'), sqlc.narg('user_id'), @source, @path,
  coalesce((select max(f.version) from files f where f.conversation_id = @conversation_id and f.path = @path), 0) + 1,
  @name, @mime_type, @size, @sha256, @delivered, @content)
returning id, version, created_at;

-- name: LatestFile :one
-- The newest version of a path, without its content.
select id, version, sha256, size, delivered, created_at from files where conversation_id = $1 and path = $2
order by version desc limit 1;

-- name: LatestFileContent :one
select content from files where conversation_id = $1 and path = $2 order by version desc limit 1;

-- name: MarkFileDelivered :exec
update files set delivered = true, last_used_at = now() where id = $1;

-- name: ConversationFiles :many
-- Every version of every file, newest first, without content.
select id, run_id, source, path, version, name, mime_type, size, delivered, created_at from files
where conversation_id = $1 order by path, version desc;

-- name: LatestFiles :many
-- The newest version of each path, with content, to put back into a new sandbox.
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
-- Attachments uploaded to a conversation, by id.
select id, name, size, path from files
where conversation_id = @conversation_id and source = 'input' and id = any(@ids::uuid[]);

-- name: FilePreviewState :one
select f.id, f.conversation_id, f.name, f.mime_type, f.size, f.preview_pages from files f where f.id = $1 and f.tenant_id = $2;

-- name: FileForPreview :one
select name, content from files where id = $1;

-- name: InsertFilePreview :exec
insert into file_previews (file_id, page, image) values ($1, $2, $3) on conflict do nothing;

-- name: SetPreviewPages :exec
update files set preview_pages = $2 where id = $1;

-- name: FilePreviewPage :one
select image from file_previews where file_id = $1 and page = $2;
