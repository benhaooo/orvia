-- name: FeishuApp :one
select * from feishu_app;

-- name: LockFeishuApp :one
-- 修改应用时用：锁住这一行到事务结束。
select * from feishu_app for update;

-- name: UseFeishuApp :one
-- 写成员的飞书账号和令牌之前，在同一事务里先确认应用没有换掉。锁住这一行到事务结束，期间应用换不了；查不到表示已经换掉。
select app_id from feishu_app where app_id = $1 for share;

-- name: SaveFeishuApp :exec
-- enabled 为 null 时不改；首次接入默认启用。
insert into feishu_app (app_id, secret, edition, agent_id, enabled)
values (@app_id, @secret, @edition, @agent_id, coalesce(sqlc.narg('enabled')::boolean, true))
on conflict (id) do update set app_id = excluded.app_id, secret = excluded.secret, edition = excluded.edition,
  agent_id = excluded.agent_id, enabled = coalesce(sqlc.narg('enabled')::boolean, feishu_app.enabled), updated_at = now();

-- name: SetFeishuInstructions :execrows
update feishu_app set instructions = sqlc.narg('instructions'), updated_at = now();

-- name: DeleteAllFeishuTokens :exec
delete from feishu_tokens;

-- name: FeishuStats :one
select
  (select count(*)::int from feishu_tokens t where t.refresh_expires_at is null or t.refresh_expires_at > now()) as authorized,
  (select count(*)::int from feishu_accounts a join feishu_app f on f.app_id = a.app_id) as linked,
  f.runs7d, f.people7d
from (
  select count(*)::int as runs7d, count(distinct r.user_id)::int as people7d
  from runs r join conversations c on c.id = r.conversation_id
  where c.kind in ('feishu_p2p', 'feishu_group') and r.started_at > now() - interval '7 days'
) f;
