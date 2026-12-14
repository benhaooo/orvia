-- name: CreateSession :exec
insert into web_sessions (tenant_id, user_id, token_hash, expires_at) values ($1, $2, $3, $4);

-- name: SessionUser :one
select u.id, u.tenant_id, u.name, u.avatar_url, u.role, u.email, (u.password_hash is not null)::bool as has_password
from web_sessions s join users u on u.id = s.user_id
where s.token_hash = $1 and s.expires_at > now() and u.status = 'active';

-- name: DeleteSession :exec
delete from web_sessions where token_hash = $1;

-- name: FirstTenant :one
select id from tenants order by created_at limit 1;

-- name: CreateTenant :one
insert into tenants (slug, name) values ($1, $2) returning id;

-- name: CreateUser :one
insert into users (tenant_id, name, role) values ($1, $2, $3) returning id;

-- name: UserByName :one
select id from users where tenant_id = $1 and name = $2;

-- name: UserName :one
select name from users where id = $1;

-- name: SetUserName :exec
update users set name = $2 where id = $1;

-- name: SetUserProfile :exec
update users set name = $2, avatar_url = $3 where id = $1;

-- name: DeleteUserSessions :exec
-- keep_hash 用于保留当前发起变更的会话；传入 '' 则清除该用户的全部会话。
delete from web_sessions where user_id = @user_id and token_hash <> @keep_hash::text;

-- name: UserActive :one
select (status = 'active')::bool from users where id = $1;

-- name: ActiveMemberName :one
select name from users where tenant_id = @tenant_id and id = @id and status = 'active' for share;
