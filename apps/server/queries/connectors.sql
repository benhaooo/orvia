-- name: TenantConnectors :many
select sqlc.embed(c),
  (select count(*)::int from connector_tools t where t.connector_id = c.id and t.removed_at is null) as tool_count,
  (select count(*)::int from connector_tools t where t.connector_id = c.id and t.removed_at is null and t.enabled) as enabled_tools,
  (select count(*)::int from connector_tools t where t.connector_id = c.id and t.removed_at is null and t.is_new) as new_tools,
  (select count(*)::int from connector_tokens k where k.connector_id = c.id) as grants,
  (select count(*)::int from audit_logs l where l.tenant_id = c.tenant_id and l.created_at > now() - interval '7 days'
     and l.tool in (select t.key from connector_tools t where t.connector_id = c.id)) as calls7d
from connectors c where c.tenant_id = $1 order by c.created_at;

-- name: TenantConnector :one
select * from connectors where id = $1 and tenant_id = $2;

-- name: ConnectorByID :one
select * from connectors where id = $1;

-- name: CreateConnector :one
insert into connectors (tenant_id, slug, name, description, template, url, transport, auth, credential, oauth, instructions,
  timeout_seconds, access, enabled)
values (@tenant_id, @slug, @name, @description, sqlc.narg('template'), @url, @transport, @auth, sqlc.narg('credential'),
  sqlc.narg('oauth'), @instructions, @timeout_seconds, @access, @enabled)
returning *;

-- name: UpdateConnector :one
-- Every setting at once (the service merges a partial change into the current row).
update connectors set name = @name, description = @description, url = @url, transport = @transport, auth = @auth,
  credential = sqlc.narg('credential'), oauth = sqlc.narg('oauth'), instructions = @instructions,
  timeout_seconds = @timeout_seconds, access = @access, enabled = @enabled, icon_url = sqlc.narg('icon_url'), updated_at = now()
where id = @id and tenant_id = @tenant_id
returning *;

-- name: SetConnectorOAuth :exec
update connectors set oauth = @oauth, credential = sqlc.narg('credential'), updated_at = now() where id = @id;

-- name: SetConnectorStatus :exec
update connectors set status = @status, status_detail = sqlc.narg('detail'), checked_at = now(),
  checked_by = coalesce(sqlc.narg('checked_by'), checked_by)
where id = @id;

-- name: SetConnectorHealth :exec
-- What a run learned; only touches the row when the status changes.
update connectors set status = @status, status_detail = sqlc.narg('detail')
where id = @id and (status <> @status or status_detail is distinct from sqlc.narg('detail'));

-- name: SetConnectorToolsChanged :exec
update connectors set tools_changed = @changed where id = @id;

-- name: DeleteConnector :one
delete from connectors where id = $1 and tenant_id = $2 returning slug;

-- name: ConnectorsToCheck :many
-- Only MCP servers: a native pack has nothing to connect to.
select * from connectors
where enabled and kind = 'mcp' and (checked_at is null or checked_at < now() - interval '24 hours')
  and (auth <> 'user_oauth' or checked_by is not null);

-- name: ConnectorTools :many
select * from connector_tools where connector_id = $1 order by removed_at nulls first, created_at, name;

-- name: UpsertConnectorTool :one
-- A tool as the server describes it now. The admin's settings (enabled, label, note, confirm) stay.
insert into connector_tools (connector_id, name, key, title, description, input_schema, read_only, destructive, label, confirm, meta)
values (@connector_id, @name, @key, @title, @description, @input_schema, @read_only, @destructive, @label, @confirm, @meta)
on conflict (connector_id, name) do update set key = excluded.key, title = excluded.title, description = excluded.description,
  input_schema = excluded.input_schema, read_only = excluded.read_only, destructive = excluded.destructive, meta = excluded.meta,
  removed_at = null, updated_at = now()
returning (xmax = 0)::bool as inserted, (connector_tools.removed_at is null)::bool as active;

-- name: RemoveMissingConnectorTools :execrows
update connector_tools set removed_at = now(), updated_at = now()
where connector_id = @connector_id and removed_at is null and not (name = any(@names::text[]));

-- name: UpdateConnectorTool :execrows
update connector_tools set enabled = @enabled, label = @label, note = @note, confirm = @confirm, is_new = false, updated_at = now()
where connector_id = @connector_id and name = @name;

-- name: SeenConnectorTools :exec
update connector_tools set is_new = false where connector_id = $1;

-- name: TenantConnectorTools :many
select t.connector_id, t.name, t.key, t.label, t.description, t.title, t.enabled, t.confirm, t.read_only, t.removed_at, t.meta,
  c.name as connector_name, c.slug, c.auth, c.kind, c.enabled as connector_enabled, c.status, c.template, c.icon_url
from connector_tools t join connectors c on c.id = t.connector_id
where c.tenant_id = $1
order by c.created_at, t.created_at, t.name;

-- name: RunConnectorTools :many
select t.name, t.key, t.label, t.description, t.note, t.input_schema, t.confirm, t.meta, sqlc.embed(c)
from connector_tools t join connectors c on c.id = t.connector_id
where c.tenant_id = @tenant_id and c.enabled and t.enabled and t.removed_at is null and t.key = any(@keys::text[])
order by c.created_at, t.created_at;

-- name: RemoveToolsFromAgents :exec
update agents set tools = coalesce((select jsonb_agg(x) from jsonb_array_elements_text(tools) x where not (x = any(@keys::text[]))), '[]'::jsonb),
  updated_at = now()
where tenant_id = @tenant_id and tools ?| @keys::text[];

-- name: ConnectorUsage :one
select count(*)::int as calls, count(*) filter (where l.is_error)::int as errors, count(distinct l.user_id)::int as people
from audit_logs l
where l.tenant_id = @tenant_id and l.created_at > now() - make_interval(days => @days::int)
  and l.tool in (select t.key from connector_tools t where t.connector_id = @connector_id);

-- name: OverviewConnectors :one
select coalesce(json_agg(d order by d.calls desc), '[]')::json from (
  select c.id, c.name, count(l.id)::int as calls, count(l.id) filter (where l.is_error)::int as errors,
         count(distinct l.user_id)::int as people
  from connectors c
  left join audit_logs l on l.tenant_id = c.tenant_id and l.created_at > now() - make_interval(days => @days::int)
    and l.tool in (select t.key from connector_tools t where t.connector_id = c.id)
  where c.tenant_id = @tenant_id
  group by c.id, c.name
) d;

-- name: ConnectorToken :one
select * from connector_tokens where connector_id = $1 and user_id = $2;

-- name: LockConnectorToken :one
select * from connector_tokens where connector_id = $1 and user_id = $2 for update;

-- name: UpsertConnectorToken :exec
insert into connector_tokens (connector_id, user_id, tenant_id, access_token, refresh_token, expires_at, scope)
values (@connector_id, @user_id, @tenant_id, @access_token, sqlc.narg('refresh_token'), sqlc.narg('expires_at'), @scope)
on conflict (connector_id, user_id) do update set access_token = excluded.access_token, refresh_token = excluded.refresh_token,
  expires_at = excluded.expires_at, scope = excluded.scope, updated_at = now();

-- name: DeleteConnectorToken :execrows
delete from connector_tokens where connector_id = $1 and user_id = $2;

-- name: UserConnectorGrants :many
select c.id, c.name, c.description, k.created_at, k.updated_at, k.expires_at
from connector_tokens k join connectors c on c.id = k.connector_id
where k.user_id = $1 order by c.name;

-- name: PersonExtras :one
-- What identity passthrough tells a connector beyond the Feishu ids: the email, and the person's id at the company's
-- single sign-on (the first OIDC identity), so a company system can match them to its own accounts.
select u.email,
  coalesce(e.external_id, '')::text as sso_subject, coalesce(p.issuer, '')::text as sso_issuer
from users u
left join lateral (select x.external_id, x.app_id from external_identities x where x.user_id = u.id and x.provider = 'oidc'
  order by x.created_at limit 1) e on true
left join identity_providers p on p.id::text = e.app_id
where u.id = $1;

-- name: IdentityForConnector :one
select e.app_id, e.external_id, e.union_id from external_identities e
where e.user_id = $1 and e.provider = 'feishu' order by e.created_at limit 1;

-- name: SetConnectorInstructions :exec
update connectors set instructions = @instructions where id = @id and instructions = '';

-- name: DeleteConnectorTokens :exec
delete from connector_tokens where connector_id = $1;

-- Native tool packs (kind <> 'mcp'): one connectors row per tenant and pack, tools described by Orvia's code.

-- name: PackTenants :many
select distinct tenant_id from channels where type = @channel_type;

-- name: PackConnectorRow :one
select * from connectors where tenant_id = @tenant_id and kind = @kind;

-- name: CreatePackConnector :one
insert into connectors (tenant_id, slug, name, description, template, url, transport, auth, instructions, kind)
values (@tenant_id, @slug, @name, @description, @template, '', 'auto', 'platform', @instructions, @kind)
on conflict (tenant_id, slug) do nothing
returning *;

-- name: UpsertPackTool :exec
-- New tools start on (Orvia ships them working); confirm follows the code (a pack tool that asks first always
-- does). The admin's enabled, label and note stay.
insert into connector_tools (connector_id, name, key, title, description, input_schema, read_only, label, confirm, meta, enabled, is_new)
values (@connector_id, @name, @name, @label, @description, @input_schema, @read_only, @label, @confirm, @meta, true, false)
on conflict (connector_id, name) do update set key = excluded.key, title = excluded.title, description = excluded.description,
  input_schema = excluded.input_schema, read_only = excluded.read_only, confirm = excluded.confirm, meta = excluded.meta,
  removed_at = null, updated_at = now();

-- name: AddToolsToAgent :exec
update agents set tools = (select coalesce(jsonb_agg(distinct x), '[]'::jsonb) from jsonb_array_elements_text(tools || to_jsonb(@names::text[])) x),
  updated_at = now()
where id = @id;
