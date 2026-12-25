-- 登录与认证：首次初始化设置、邮箱密码登录、OIDC 提供方及企业登录配置。

-- name: Deployment :one
select name, member_password_login, sso_auto_redirect from deployment;

-- name: AdminLock :exec
-- 在创建首个管理员或移除管理员登录方式时加锁，防止并发请求同时绕过校验。
select pg_advisory_xact_lock(hashtext('orvia:admins'));

-- name: HasAdmin :one
select exists (select 1 from users where role = 'admin')::bool;

-- name: PasswordAdmins :one
-- 统计可始终通过密码登录的活跃管理员数：保证 SSO 故障时仍保留管理员兜底入口。
select count(*)::int from users where role = 'admin' and status = 'active' and password_hash is not null;

-- name: SetDeploymentName :exec
update deployment set name = $1;

-- name: SetSignInSettings :exec
update deployment set member_password_login = $1, sso_auto_redirect = $2;

-- name: UserByEmail :one
select id, role, status, password_hash from users where lower(email) = lower(@email::text);

-- name: CreateAccount :one
insert into users (name, role, email, password_hash) values ($1, $2, sqlc.narg('email'), sqlc.narg('password_hash'))
returning id;

-- name: UserPassword :one
select password_hash from users where id = $1;

-- name: SetUserPassword :execrows
update users set password_hash = sqlc.narg('password_hash') where id = @id;

-- name: SetUserEmail :execrows
update users set email = sqlc.narg('email') where id = @id;

-- name: CountSignInFailures :one
select count(*)::int from sign_in_failures where key = $1 and created_at > now() - make_interval(mins => @minutes::int);

-- name: RecordSignInFailure :exec
insert into sign_in_failures (key) values ($1);

-- name: ClearSignInFailures :exec
delete from sign_in_failures where key = $1;

-- name: PruneSignInFailures :exec
delete from sign_in_failures where created_at < now() - interval '1 day';

-- name: OIDCProvider :one
select * from oidc_provider;

-- name: SaveOIDCProvider :one
-- client_secret 为 null 时保留库中原有密钥：管理后台前端不会回显或回传该密钥。
-- 密钥只能发给它所属的身份源：已有密钥、改了 issuer 又没有带新密钥时不修改，也不返回行。
insert into oidc_provider (name, issuer, client_id, client_secret, scopes, enabled, auto_create, allowed_domains)
values (@name, @issuer, @client_id, sqlc.narg('client_secret'), @scopes, @enabled, @auto_create, @allowed_domains::text[])
on conflict (id) do update set name = excluded.name, issuer = excluded.issuer, client_id = excluded.client_id,
  client_secret = coalesce(excluded.client_secret, oidc_provider.client_secret), scopes = excluded.scopes, enabled = excluded.enabled,
  auto_create = excluded.auto_create, allowed_domains = excluded.allowed_domains, updated_at = now()
where excluded.client_secret is not null or oidc_provider.client_secret is null or oidc_provider.issuer = excluded.issuer
returning *;

-- name: DeleteOIDCProvider :execrows
delete from oidc_provider;

-- name: DeleteOIDCAccounts :exec
delete from oidc_accounts;

-- name: OIDCMember :one
select a.user_id, u.status from oidc_accounts a join users u on u.id = a.user_id where a.issuer = $1 and a.subject = $2;

-- name: SaveOIDCAccount :exec
insert into oidc_accounts (user_id, issuer, subject) values ($1, $2, $3)
on conflict (user_id) do update set issuer = excluded.issuer, subject = excluded.subject;

-- name: RefreshProfile :exec
-- 若认证提供方未返回头像，则保留用户原有头像不变。
update users set name = @name, avatar_url = coalesce(sqlc.narg('avatar_url'), avatar_url) where id = @id;

-- name: IsBotMadeMember :one
-- 判断是否是由飞书机器人自动创建的成员（用户在登录 Web 端前先私聊机器人触发）：仅有飞书账号、无其他登录方式且未经管理员配置。从 Web 端关联该飞书账号时会将其合并并删除。
select (u.role = 'member' and u.password_hash is null and u.email is null
  and not exists (select 1 from oidc_accounts a where a.user_id = u.id))::bool
from users u where u.id = $1;

-- 将一个成员名下的所有资产迁移至另一个成员（MergeMember 在同一事务中按此顺序执行）。

-- name: MoveFeishuAccount :exec
update feishu_accounts set user_id = @to_id where user_id = @from_id;

-- name: MoveFeishuToken :exec
update feishu_tokens set user_id = @to_id where user_id = @from_id;

-- name: MoveOIDCAccount :exec
update oidc_accounts set user_id = @to_id where user_id = @from_id;

-- name: MergeConnectorTokens :exec
-- 两个成员都授权过的连接器，保留目标成员的令牌。
delete from connector_tokens t where t.user_id = @from_id
  and exists (select 1 from connector_tokens k where k.user_id = @to_id and k.connector_id = t.connector_id);

-- name: MoveConnectorTokens :exec
update connector_tokens set user_id = @to_id where user_id = @from_id;

-- name: MoveConversations :exec
update conversations set user_id = @to_id where user_id = @from_id;

-- name: MoveRuns :exec
update runs set user_id = @to_id where user_id = @from_id;

-- name: MoveUserMessages :exec
update user_messages set user_id = @to_id where user_id = @from_id;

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

-- name: DeleteAllSessions :exec
delete from web_sessions where user_id = $1;

-- name: DeleteMergedUser :exec
delete from users where id = $1;

-- name: LinkedAccounts :one
-- 成员现在能用的外部账号：当前飞书应用下的，和当前身份源下的。sso 是登录按钮上的文字，没有关联单点登录时为空。
select exists (select 1 from feishu_accounts a join feishu_app f on f.app_id = a.app_id where a.user_id = @user_id)::bool as feishu,
  coalesce((select p.name from oidc_accounts a join oidc_provider p on p.issuer = a.issuer where a.user_id = @user_id), '')::text as sso;

-- name: DeleteFeishuAccount :exec
delete from feishu_accounts where user_id = $1;

-- name: SetAvatarIfEmpty :exec
update users set avatar_url = $2 where id = $1 and avatar_url is null;
