-- The admin "接入" page.

-- name: TenantFeishuChannel :one
select * from channels where tenant_id = $1 and type = 'feishu' order by created_at limit 1;

-- name: FeishuStats :one
select
  (select count(*)::int from user_tokens t where t.provider = 'feishu' and t.app_id = @app_id
     and (t.refresh_expires_at is null or t.refresh_expires_at > now())) as authorized,
  (select count(*)::int from external_identities e where e.provider = 'feishu' and e.app_id = @app_id) as linked,
  (select count(*)::int from runs r where r.tenant_id = @tenant_id and r.source->>'type' = 'feishu' and r.source->>'appId' = @app_id::text
     and r.created_at > now() - interval '7 days') as runs7d,
  (select count(distinct r.user_id)::int from runs r where r.tenant_id = @tenant_id and r.source->>'type' = 'feishu' and r.source->>'appId' = @app_id::text
     and r.created_at > now() - interval '7 days') as people7d;

-- name: CreateChannel :exec
insert into channels (tenant_id, type, name, app_id, secret, settings, agent_id, enabled) values ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: UpdateFeishuChannel :exec
update channels set app_id = @app_id, settings = @settings, agent_id = @agent_id,
  secret = coalesce(sqlc.narg('secret'), secret), enabled = coalesce(sqlc.narg('enabled'), enabled), updated_at = now()
where id = @id;

-- name: SetChannelSecret :exec
update channels set secret = $2, settings = $3 where id = $1;
