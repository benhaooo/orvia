-- 管理后台：用量概览、审计日志与成员列表。列表直接由 Postgres 组装为前端所需结构的 JSON 返回。

-- name: OverviewTotals :one
select count(*)::int as runs,
       count(*) filter (where status = 'succeeded')::int as succeeded,
       count(distinct user_id)::int as users,
       coalesce(sum(coalesce((usage->>'totalTokens')::bigint, 0)), 0)::bigint as tokens,
       coalesce(sum(coalesce((usage->>'cost')::float8, 0)), 0)::float8 as cost
from runs where started_at > now() - make_interval(days => @days::int);

-- name: OverviewToolTotals :one
select count(*)::int as calls, count(*) filter (where is_error)::int as errors
from audit_logs where created_at > now() - make_interval(days => @days::int);

-- name: OverviewDaily :one
select coalesce(json_agg(d order by d.day), '[]')::json from (
  select to_char(date_trunc('day', started_at at time zone 'Asia/Shanghai'), 'YYYY-MM-DD') as day,
         count(*)::int as runs, count(distinct user_id)::int as users,
         coalesce(sum(coalesce((usage->>'totalTokens')::bigint, 0)), 0)::bigint as tokens
  from runs where started_at > now() - make_interval(days => @days::int)
  group by 1
) d;

-- name: OverviewByAgent :one
select coalesce(json_agg(d order by d.runs desc), '[]')::json from (
  select a.name, count(*)::int as runs, coalesce(sum(coalesce((r.usage->>'totalTokens')::bigint, 0)), 0)::bigint as tokens
  from runs r join agents a on a.id = r.agent_id
  where r.started_at > now() - make_interval(days => @days::int)
  group by a.name order by 2 desc limit 10
) d;

-- name: OverviewByUser :one
select coalesce(json_agg(d order by d.runs desc), '[]')::json from (
  select u.name, count(*)::int as runs, coalesce(sum(coalesce((r.usage->>'totalTokens')::bigint, 0)), 0)::bigint as tokens
  from runs r join users u on u.id = r.user_id
  where r.started_at > now() - make_interval(days => @days::int)
  group by u.id, u.name order by 2 desc limit 10
) d;

-- name: ToolStats :many
-- 工具改过名时，label 是最近一次调用时的名称。
select tool, ((array_agg(label order by created_at desc))[1])::text as label,
       count(*)::int as calls, count(*) filter (where is_error)::int as errors
from audit_logs where created_at > now() - make_interval(days => @days::int)
group by tool order by 3 desc;

-- name: OverviewByEntry :one
select coalesce(json_agg(d order by d.runs desc), '[]')::json from (
  select c.kind as entry, count(*)::int as runs
  from runs r join conversations c on c.id = r.conversation_id
  where r.started_at > now() - make_interval(days => @days::int)
  group by c.kind
) d;

-- name: AuditLog :one
select coalesce(json_agg(d order by d.at desc), '[]')::json from (
  select l.id, l.created_at as at, l.label, l.summary, l.args, left(l.output, 600) as output, l.is_error as "isError",
         l.duration_ms as "durationMs", u.name as "userName", a.name as "agentName", c.kind as entry
  from audit_logs l
  left join users u on u.id = l.user_id
  left join agents a on a.id = l.agent_id
  left join runs r on r.id = l.run_id
  left join conversations c on c.id = r.conversation_id
  where (sqlc.narg('before')::timestamptz is null or l.created_at < sqlc.narg('before')::timestamptz)
    and (sqlc.narg('tools')::text[] is null or l.tool = any(sqlc.narg('tools')::text[]))
    and (sqlc.narg('connector_id')::uuid is null or l.connector_id = sqlc.narg('connector_id')::uuid)
  order by l.created_at desc
  limit @row_limit::int
) d;

-- name: Members :one
select coalesce(json_agg(d order by d."lastActiveAt" desc nulls last, d."createdAt"), '[]')::json from (
  select u.id, u.name, u.avatar_url as "avatarUrl", u.role, u.status, u.created_at as "createdAt", u.email,
         u.password_hash is not null as "hasPassword",
         exists (select 1 from feishu_accounts a join feishu_app f on f.app_id = a.app_id where a.user_id = u.id) as feishu,
         exists (select 1 from oidc_accounts a join oidc_provider p on p.issuer = a.issuer where a.user_id = u.id) as sso,
         (select max(r.started_at) from runs r where r.user_id = u.id) as "lastActiveAt",
         (select count(*)::int from runs r where r.user_id = u.id) as runs,
         exists (select 1 from feishu_tokens t where t.user_id = u.id) as authorized
  from users u
) d;

-- name: UpdateMember :execrows
update users set role = coalesce(sqlc.narg('role'), role), status = coalesce(sqlc.narg('status'), status)
where id = @id;
