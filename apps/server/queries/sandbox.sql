-- name: SandboxSettings :one
select * from sandbox_settings where tenant_id = $1;

-- name: UpsertSandboxSettings :one
-- template（默认规格）仅在首次保存时写入；后续变更由 SetSandboxSpecs 负责更新。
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
-- 要求配置行已存在（调用前 service 会先保存当前配置）。
update sandbox_settings set specs = @specs, template = @template, updated_at = now() where tenant_id = @tenant_id;

-- name: SandboxTenants :many
-- 返回仍有未销毁沙箱或保留文件的租户：供清理任务遍历，无论该租户是否保存过沙箱配置（也包含关闭沙箱功能后的租户）。
select tenant_id from sandboxes where killed_at is null
union
select distinct tenant_id from files;

-- name: ConversationSandbox :one
select * from sandboxes where conversation_id = $1;

-- name: LockSandboxRoom :exec
-- 事务级锁，持续至事务结束，确保跨进程统计运行中沙箱数与占用名额为原子操作。
select pg_advisory_xact_lock(hashtextextended('sandbox-room:' || @tenant_id::text, 0));

-- name: ClaimNewSandbox :exec
-- 为正在创建的沙箱占位：在沙箱服务返回真实 ID 前，先写入 sandbox_id 为空的记录。
insert into sandboxes (conversation_id, tenant_id, sandbox_id, template, network) values ($1, $2, '', $3, $4)
on conflict (conversation_id) do update set sandbox_id = '', template = excluded.template, network = excluded.network,
  created_at = now(), last_used_at = now(), killed_at = null;

-- name: SetSandboxID :exec
update sandboxes set sandbox_id = @sandbox_id, last_used_at = now() where conversation_id = @conversation_id;

-- name: RestoreSandboxUse :exec
-- 恢复沙箱失败时，回退 last_used_at 以释放之前预占的名额。
update sandboxes set last_used_at = @last_used_at where conversation_id = @conversation_id;

-- name: ClaimEphemeral :one
insert into sandbox_ephemeral (tenant_id, expires_at) values (@tenant_id, now() + make_interval(secs => @seconds::int))
returning id;

-- name: ReleaseEphemeral :exec
delete from sandbox_ephemeral where id = $1;

-- name: DeleteExpiredEphemeral :exec
delete from sandbox_ephemeral where expires_at < now();

-- name: TouchSandbox :exec
update sandboxes set last_used_at = now() where conversation_id = $1;

-- name: KillSandboxRow :exec
update sandboxes set killed_at = now() where conversation_id = $1;

-- name: ActiveSandboxes :one
-- 统计并发上限内已占用的名额：空闲窗口期内仍在运行的对话沙箱（排除当前对话）加上临时预览实例。若创建时占位但进程异常退出导致超过 3 分钟仍未拿到 sandbox_id，则不再计入。
select ((select count(*) from sandboxes s
  where s.tenant_id = @tenant_id and s.killed_at is null and s.conversation_id <> @conversation_id
    and s.last_used_at > now() - make_interval(mins => @idle_minutes::int)
    and (s.sandbox_id <> '' or s.last_used_at > now() - interval '3 minutes'))
  + (select count(*) from sandbox_ephemeral e where e.tenant_id = @tenant_id and e.expires_at > now()))::int;

-- name: LiveSandboxes :many
select s.*, c.kind, c.title, c.deleted_at as conversation_deleted_at,
  coalesce((select u.name from runs r join users u on u.id = r.user_id where r.conversation_id = s.conversation_id
   order by r.created_at desc limit 1), '')::text as last_user
from sandboxes s join conversations c on c.id = s.conversation_id
where s.tenant_id = $1 and s.killed_at is null and s.sandbox_id <> '' order by s.last_used_at desc;

-- name: SandboxesToKill :many
-- 筛选待清理的沙箱：所属对话已删除、超过 3 分钟未拿到 sandbox_id 的异常占位、超过 keep_days 未使用，或超出 max_paused 暂停上限（按最久未使用淘汰）。
select s.conversation_id, s.sandbox_id from sandboxes s join conversations c on c.id = s.conversation_id
where s.tenant_id = @tenant_id and s.killed_at is null and (
  c.deleted_at is not null
  or (s.sandbox_id = '' and s.last_used_at < now() - interval '3 minutes')
  or s.last_used_at < now() - make_interval(days => @keep_days::int)
  or (@max_paused::int > 0 and s.last_used_at < now() - make_interval(mins => @idle_minutes::int) and s.conversation_id in (
    select p.conversation_id from sandboxes p where p.tenant_id = @tenant_id and p.killed_at is null
      and p.last_used_at < now() - make_interval(mins => @idle_minutes::int)
    order by p.last_used_at desc offset @max_paused::int)));
