-- name: FeishuChannels :many
select id, tenant_id, app_id, secret, settings, enabled from channels where type = 'feishu';

-- name: FeishuChannelByApp :one
select id, secret, settings from channels where type = 'feishu' and app_id = $1;

-- name: EnabledFeishuChannel :one
select id, tenant_id, agent_id from channels where type = 'feishu' and app_id = $1 and enabled;

-- name: FirstFeishuAppID :one
select app_id from channels where tenant_id = $1 and type = 'feishu' order by created_at limit 1;

-- name: ChannelApp :one
select app_id, enabled from channels where id = $1;

-- name: IdentityByOpenID :one
select e.user_id, e.tenant_id, u.name, u.status
from external_identities e join users u on u.id = e.user_id
where e.provider = 'feishu' and e.app_id = $1 and e.external_id = $2;

-- name: IdentityOfUser :one
select external_id, tenant_id from external_identities where user_id = $1 and provider = 'feishu' and app_id = $2;

-- name: CreateIdentity :exec
insert into external_identities (tenant_id, user_id, provider, app_id, external_id, union_id) values ($1, $2, 'feishu', $3, $4, $5);

-- name: KnownNames :many
select e.external_id, u.name
from external_identities e join users u on u.id = e.user_id
where e.provider = 'feishu' and e.app_id = @app_id and e.external_id = any(@open_ids::text[]) and u.name <> @unknown_name::text;

-- name: TenantForApp :one
select coalesce(
  (select c.tenant_id from channels c where c.type = 'feishu' and c.app_id = $1),
  (select t.id from tenants t order by t.created_at limit 1)
)::uuid as tenant_id;

-- name: LockUserToken :one
select id, access_token, refresh_token, expires_at, refresh_expires_at
from user_tokens where user_id = $1 and provider = 'feishu' and app_id = $2
for update;

-- name: UpdateUserToken :exec
update user_tokens set access_token = $2, refresh_token = $3, expires_at = $4, refresh_expires_at = $5, scope = $6, updated_at = now()
where id = $1;

-- name: UpsertUserToken :exec
insert into user_tokens (tenant_id, user_id, provider, app_id, access_token, refresh_token, expires_at, refresh_expires_at, scope, updated_at)
values ($1, $2, 'feishu', $3, $4, $5, $6, $7, $8, now())
on conflict (user_id, provider, app_id) do update set
  access_token = excluded.access_token, refresh_token = excluded.refresh_token, expires_at = excluded.expires_at,
  refresh_expires_at = excluded.refresh_expires_at, scope = excluded.scope, updated_at = now();

-- name: DeleteUserToken :exec
delete from user_tokens where user_id = $1 and provider = 'feishu' and app_id = $2;

-- name: DeleteExpiringUserToken :exec
delete from user_tokens where user_id = $1 and provider = 'feishu' and app_id = $2 and expires_at < now() + interval '5 minutes';

-- name: WriteConnectionStatus :exec
insert into integration_status (platform, app_id, state, error, updated_at) values ('feishu', $1, $2, $3, now())
on conflict (platform, app_id) do update set state = excluded.state, error = excluded.error, updated_at = now();

-- name: RefreshConnectionStatus :exec
update integration_status set state = $2, updated_at = now() where platform = 'feishu' and app_id = $1;

-- name: MarkConnectionEvent :exec
-- A new row stays stale (updated an hour ago) until the connection itself reports.
insert into integration_status (platform, app_id, state, updated_at, last_event_at) values ('feishu', $1, 'connected', now() - interval '1 hour', now())
on conflict (platform, app_id) do update set last_event_at = now();

-- name: ConnectionStatus :one
select state, error, updated_at, last_event_at from integration_status where platform = 'feishu' and app_id = $1;

-- name: UserTenant :one
select tenant_id from users where id = $1;

-- name: EnabledPackTools :many
select t.name from connector_tools t join connectors c on c.id = t.connector_id
where c.tenant_id = @tenant_id and c.kind = @kind and c.enabled and t.enabled and t.removed_at is null;

-- name: PackConnector :one
select id, enabled from connectors where tenant_id = @tenant_id and kind = @kind;

-- name: HasUserToken :one
select exists (select 1 from user_tokens where user_id = $1 and provider = 'feishu' and app_id = $2)::bool;
