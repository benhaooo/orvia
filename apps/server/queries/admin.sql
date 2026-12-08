-- The admin console: usage overview, audit log, members. Lists come back as JSON built by Postgres, in the shape
-- the web app reads.
-- Messages taken into another reply (status merged) are not counted: they got no reply of their own.

-- name: OverviewTotals :one
select count(*)::int as runs,
       count(*) filter (where status = 'succeeded')::int as succeeded,
       count(distinct user_id)::int as users,
       coalesce(sum(coalesce((usage->>'totalTokens')::bigint, 0)), 0)::bigint as tokens,
       coalesce(sum(coalesce((usage->>'cost')::float8, 0)), 0)::float8 as cost
from runs where tenant_id = @tenant_id and created_at > now() - make_interval(days => @days::int) and status <> 'merged';

-- name: OverviewToolTotals :one
select count(*)::int as calls, count(*) filter (where is_error)::int as errors
from audit_logs where tenant_id = @tenant_id and created_at > now() - make_interval(days => @days::int);

-- name: OverviewDaily :one
select coalesce(json_agg(d order by d.day), '[]')::json from (
  select to_char(date_trunc('day', created_at at time zone 'Asia/Shanghai'), 'YYYY-MM-DD') as day,
         count(*)::int as runs, count(distinct user_id)::int as users,
         coalesce(sum(coalesce((usage->>'totalTokens')::bigint, 0)), 0)::bigint as tokens
  from runs where tenant_id = @tenant_id and created_at > now() - make_interval(days => @days::int) and status <> 'merged'
  group by 1
) d;

-- name: OverviewByAgent :one
select coalesce(json_agg(d order by d.runs desc), '[]')::json from (
  select a.name, count(*)::int as runs, coalesce(sum(coalesce((r.usage->>'totalTokens')::bigint, 0)), 0)::bigint as tokens
  from runs r join agents a on a.id = r.agent_id
  where r.tenant_id = @tenant_id and r.created_at > now() - make_interval(days => @days::int) and r.status <> 'merged'
  group by a.name order by 2 desc limit 10
) d;

-- name: OverviewByUser :one
select coalesce(json_agg(d order by d.runs desc), '[]')::json from (
  select u.name, count(*)::int as runs, coalesce(sum(coalesce((r.usage->>'totalTokens')::bigint, 0)), 0)::bigint as tokens
  from runs r join users u on u.id = r.user_id
  where r.tenant_id = @tenant_id and r.created_at > now() - make_interval(days => @days::int) and r.status <> 'merged'
  group by u.id, u.name order by 2 desc limit 10
) d;

-- name: ToolStats :many
select tool, count(*)::int as calls, count(*) filter (where is_error)::int as errors
from audit_logs where tenant_id = @tenant_id and created_at > now() - make_interval(days => @days::int)
group by tool order by 2 desc;

-- name: OverviewBySource :one
select coalesce(json_agg(d order by d.runs desc), '[]')::json from (
  select coalesce(source->>'type', 'other') as source, count(*)::int as runs
  from runs where tenant_id = @tenant_id and created_at > now() - make_interval(days => @days::int) and status <> 'merged'
  group by 1
) d;

-- name: AuditLog :one
select coalesce(json_agg(d order by d.at desc), '[]')::json from (
  select l.id, l.created_at as at, l.tool, l.args, left(l.output, 600) as output, l.is_error as "isError",
         l.duration_ms as "durationMs", u.name as "userName", a.name as "agentName", r.source->>'type' as source
  from audit_logs l
  left join users u on u.id = l.user_id
  left join agents a on a.id = l.agent_id
  left join runs r on r.id = l.run_id
  where l.tenant_id = @tenant_id
    and (sqlc.narg('before')::timestamptz is null or l.created_at < sqlc.narg('before')::timestamptz)
    and (sqlc.narg('tool')::text is null or l.tool = sqlc.narg('tool')::text)
    and (sqlc.narg('prefix')::text is null or left(l.tool, length(sqlc.narg('prefix')::text)) = sqlc.narg('prefix')::text)
  order by l.created_at desc
  limit @row_limit::int
) d;

-- name: Members :one
select coalesce(json_agg(d order by d."lastActiveAt" desc nulls last, d."createdAt"), '[]')::json from (
  select u.id, u.name, u.avatar_url as "avatarUrl", u.role, u.status, u.created_at as "createdAt", u.email,
         u.password_hash is not null as "hasPassword",
         -- [{ type: feishu | oidc, name: the OIDC provider's button name or null }]
         coalesce((select json_agg(distinct jsonb_build_object('type', e.provider, 'name', p.name)) from external_identities e
                   left join identity_providers p on e.provider = 'oidc' and p.id::text = e.app_id
                   where e.user_id = u.id), '[]') as "signIns",
         (select max(r.created_at) from runs r where r.user_id = u.id) as "lastActiveAt",
         (select count(*)::int from runs r where r.user_id = u.id) as runs,
         exists (select 1 from user_tokens t where t.user_id = u.id) as authorized
  from users u where u.tenant_id = @tenant_id
) d;

-- name: UpdateMember :execrows
update users set role = coalesce(sqlc.narg('role'), role), status = coalesce(sqlc.narg('status'), status)
where id = @id and tenant_id = @tenant_id;
