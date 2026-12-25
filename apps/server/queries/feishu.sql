-- 「当前应用」指 feishu_app 里的那一个。换应用后，别的应用留下的账号行还在，但不算已关联。

-- name: FeishuMember :one
-- 先按 open_id 找；换过应用时 open_id 对不上，再按 union_id 找。
select a.user_id, a.app_id, a.open_id, u.name, u.status
from feishu_accounts a join users u on u.id = a.user_id
where (a.app_id = @app_id and a.open_id = @open_id) or a.union_id = sqlc.narg('union_id')
order by (a.app_id = @app_id and a.open_id = @open_id) desc
limit 1;

-- name: SaveFeishuAccount :exec
insert into feishu_accounts (user_id, app_id, open_id, union_id) values ($1, $2, $3, $4)
on conflict (user_id) do update set app_id = excluded.app_id, open_id = excluded.open_id, union_id = excluded.union_id;

-- name: FeishuOpenID :one
-- 成员在当前应用下的 open_id；查不到表示还没有关联飞书。
select a.open_id from feishu_accounts a join feishu_app f on f.app_id = a.app_id where a.user_id = $1;

-- name: KnownNames :many
select a.open_id, u.name
from feishu_accounts a join feishu_app f on f.app_id = a.app_id join users u on u.id = a.user_id
where a.open_id = any(@open_ids::text[]) and u.name <> @unknown_name::text;

-- name: LockFeishuToken :one
select access_token, refresh_token, expires_at, refresh_expires_at from feishu_tokens where user_id = $1 for update;

-- name: UpdateFeishuToken :exec
update feishu_tokens set access_token = $2, refresh_token = $3, expires_at = $4, refresh_expires_at = $5, scope = $6, updated_at = now()
where user_id = $1;

-- name: SaveFeishuToken :execrows
-- 授权途中换了应用时写入 0 行：令牌属于旧应用。锁住 feishu_app 这一行，换应用的事务才能把刚写入的令牌也清掉。
insert into feishu_tokens (user_id, access_token, refresh_token, expires_at, refresh_expires_at, scope)
select @user_id::uuid, @access_token::text, sqlc.narg('refresh_token')::text, @expires_at::timestamptz, sqlc.narg('refresh_expires_at')::timestamptz, @scope::text
from feishu_app where app_id = @app_id for share
on conflict (user_id) do update set
  access_token = excluded.access_token, refresh_token = excluded.refresh_token, expires_at = excluded.expires_at,
  refresh_expires_at = excluded.refresh_expires_at, scope = excluded.scope, updated_at = now();

-- name: HasFeishuToken :one
select exists (select 1 from feishu_tokens where user_id = $1)::bool;

-- name: DeleteFeishuToken :exec
delete from feishu_tokens where user_id = $1;

-- name: DeleteExpiringFeishuToken :exec
delete from feishu_tokens where user_id = $1 and expires_at < now() + interval '5 minutes';

-- name: WriteFeishuConnection :exec
insert into feishu_connection (app_id, state, error) values ($1, $2, $3)
on conflict (id) do update set app_id = excluded.app_id, state = excluded.state, error = excluded.error, updated_at = now(),
  last_event_at = case when feishu_connection.app_id = excluded.app_id then feishu_connection.last_event_at end;

-- name: MarkFeishuEvent :exec
update feishu_connection set last_event_at = now() where app_id = $1;

-- name: FeishuConnection :one
select state, error, updated_at, last_event_at from feishu_connection where app_id = $1;

-- name: EnabledPackTools :many
select t.name from connector_tools t join connectors c on c.id = t.connector_id
where c.kind = @kind and c.enabled and t.enabled and t.removed_at is null;

-- name: PackConnector :one
select id, enabled from connectors where kind = @kind;
