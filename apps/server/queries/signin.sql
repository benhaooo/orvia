-- Sign-in: first-run setup, email + password, OIDC providers, and the tenant's sign-in settings.

-- name: SignInTenant :one
select id, name, member_password_login, sso_auto_redirect from tenants order by created_at limit 1;

-- name: TenantSettings :one
select name, member_password_login, sso_auto_redirect from tenants where id = $1;

-- name: AdminLock :exec
-- Held while creating the first admin or taking away an admin's way in, so two requests can't both pass the check.
select pg_advisory_xact_lock(hashtext('orvia:admins:' || @tenant_id::text));

-- name: HasAdmin :one
select exists (select 1 from users where tenant_id = $1 and role = 'admin')::bool;

-- name: PasswordAdmins :one
-- Admins who can always sign in: the way in that stays when SSO breaks.
select count(*)::int from users where tenant_id = $1 and role = 'admin' and status = 'active' and password_hash is not null;

-- name: SetTenantName :exec
update tenants set name = $2 where id = $1;

-- name: SetSignInSettings :exec
update tenants set member_password_login = $2, sso_auto_redirect = $3 where id = $1;

-- name: UserByEmail :one
select id, tenant_id, role, status, password_hash from users where tenant_id = $1 and lower(email) = lower(@email::text);

-- name: CreateAccount :one
insert into users (tenant_id, name, role, email, password_hash) values ($1, $2, $3, sqlc.narg('email'), sqlc.narg('password_hash'))
returning id;

-- name: UserPassword :one
select password_hash from users where id = $1;

-- name: SetUserPassword :execrows
update users set password_hash = sqlc.narg('password_hash') where id = @id and tenant_id = @tenant_id;

-- name: SetUserEmail :execrows
update users set email = sqlc.narg('email') where id = @id and tenant_id = @tenant_id;

-- name: CountSignInFailures :one
select count(*)::int from sign_in_failures where key = $1 and created_at > now() - make_interval(mins => @minutes::int);

-- name: RecordSignInFailure :exec
insert into sign_in_failures (key) values ($1);

-- name: ClearSignInFailures :exec
delete from sign_in_failures where key = $1;

-- name: PruneSignInFailures :exec
delete from sign_in_failures where created_at < now() - interval '1 day';

-- name: IdentityProviders :many
select * from identity_providers where tenant_id = $1 order by created_at;

-- name: IdentityProvider :one
select * from identity_providers where id = $1;

-- name: CreateIdentityProvider :one
insert into identity_providers (tenant_id, type, name, issuer, client_id, client_secret, scopes, enabled, auto_create, allowed_domains)
values (@tenant_id, 'oidc', @name, @issuer, @client_id, sqlc.narg('client_secret'), @scopes, @enabled, @auto_create, @allowed_domains::text[])
returning *;

-- name: UpdateIdentityProvider :one
-- A null client_secret keeps the stored one: the console never sees it.
update identity_providers set name = @name, issuer = @issuer, client_id = @client_id,
  client_secret = coalesce(sqlc.narg('client_secret'), client_secret), scopes = @scopes, enabled = @enabled,
  auto_create = @auto_create, allowed_domains = @allowed_domains::text[], updated_at = now()
where id = @id and tenant_id = @tenant_id
returning *;

-- name: DeleteIdentityProvider :execrows
delete from identity_providers where id = $1 and tenant_id = $2;

-- name: DeleteProviderIdentities :exec
delete from external_identities where provider = 'oidc' and app_id = @provider_id::text;

-- name: IdentityByExternal :one
select e.user_id, u.status from external_identities e join users u on u.id = e.user_id
where e.provider = $1 and e.app_id = $2 and e.external_id = $3;

-- name: LinkIdentity :exec
insert into external_identities (tenant_id, user_id, provider, app_id, external_id) values ($1, $2, $3, $4, $5);

-- name: RefreshProfile :exec
-- A provider that sends no picture leaves the avatar as it was.
update users set name = @name, avatar_url = coalesce(sqlc.narg('avatar_url'), avatar_url) where id = @id;

-- name: IsBotMadeMember :one
-- A member the Feishu bot created on its own when someone messaged it before signing in to the web: nothing but a
-- Feishu identity, no other way in, nothing an admin set. Linking that Feishu account from the web merges it away.
select (u.role = 'member' and u.password_hash is null and u.email is null
  and not exists (select 1 from external_identities e where e.user_id = u.id and e.provider <> 'feishu'))::bool
from users u where u.id = $1;

-- Moving everything of one member onto another (MergeMember, in this order, in one transaction). Rows that would
-- clash with the target's own (one token per provider/app or connector) keep the target's.

-- name: MergeUserTokens :exec
delete from user_tokens t where t.user_id = @from_id
  and exists (select 1 from user_tokens k where k.user_id = @to_id and k.provider = t.provider and k.app_id = t.app_id);

-- name: MoveUserTokens :exec
update user_tokens set user_id = @to_id where user_id = @from_id;

-- name: MergeConnectorTokens :exec
delete from connector_tokens t where t.user_id = @from_id
  and exists (select 1 from connector_tokens k where k.user_id = @to_id and k.connector_id = t.connector_id);

-- name: MoveConnectorTokens :exec
update connector_tokens set user_id = @to_id where user_id = @from_id;

-- name: MoveIdentities :exec
update external_identities set user_id = @to_id where user_id = @from_id;

-- name: MoveConversations :exec
update conversations set user_id = @to_id where user_id = @from_id;

-- name: MoveRuns :exec
update runs set user_id = @to_id where user_id = @from_id;

-- name: MoveMessages :exec
update messages set user_id = @to_id where user_id = @from_id;

-- name: MovePendingActions :exec
update pending_actions set user_id = @to_id where user_id = @from_id;

-- name: MoveAuditLogs :exec
update audit_logs set user_id = @to_id where user_id = @from_id;

-- name: MoveScheduledTasks :exec
update scheduled_tasks set user_id = @to_id where user_id = @from_id;

-- name: MoveFiles :exec
update files set user_id = @to_id where user_id = @from_id;

-- name: MoveConnectorChecks :exec
update connectors set checked_by = @to_id where checked_by = @from_id;

-- name: MoveSkillAuthors :exec
update skills set created_by = @to_id where created_by = @from_id;

-- name: MoveConnectorAccess :exec
-- access.users lists member ids who may use a connector.
update connectors set access = jsonb_set(access, '{users}', (
  select coalesce(jsonb_agg(distinct case when v = @from_id::text then @to_id::text else v end), '[]'::jsonb)
  from jsonb_array_elements_text(access->'users') v))
where access->'users' ? @from_id::text;

-- name: DeleteAllSessions :exec
delete from web_sessions where user_id = $1;

-- name: DeleteMergedUser :exec
delete from users where id = $1;

-- name: UserFeishuLinked :one
select exists (select 1 from external_identities where user_id = $1 and provider = 'feishu')::bool;

-- name: UserSSOProviders :many
select p.name from external_identities e join identity_providers p on p.id::text = e.app_id
where e.user_id = $1 and e.provider = 'oidc' order by e.created_at;

-- name: DeleteFeishuTokens :exec
delete from user_tokens where user_id = $1 and provider = 'feishu';

-- name: DeleteFeishuIdentities :exec
delete from external_identities where user_id = $1 and provider = 'feishu';

-- name: SetAvatarIfEmpty :exec
update users set avatar_url = $2 where id = $1 and avatar_url is null;
