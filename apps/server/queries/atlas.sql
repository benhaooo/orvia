-- 管理后台全景图（Atlas）：统计一段时间内各入口的成员活跃情况及 Agent 访问的资源。

-- name: AtlasTotals :one
select count(*)::int as runs, count(distinct r.user_id)::int as users,
       coalesce(sum((r.usage->>'totalTokens')::bigint), 0)::bigint as tokens
from runs r where r.started_at > now() - make_interval(days => @days::int);

-- name: ActiveMembers :one
select count(*)::int from users where status = 'active';

-- name: AtlasPeople :one
select coalesce(json_agg(d order by d.runs desc, d.last desc), '[]')::json from (
  select u.id, u.name, u.avatar_url as "avatarUrl", count(*)::int as runs, max(r.started_at) as last
  from runs r join users u on u.id = r.user_id
  where r.started_at > now() - make_interval(days => @days::int)
  group by u.id order by runs desc, max(r.started_at) desc limit 12
) d;

-- name: AtlasFlows :many
select r.user_id, c.kind as entry, count(*)::int as runs
from runs r join conversations c on c.id = r.conversation_id
where r.started_at > now() - make_interval(days => @days::int)
group by 1, 2;

-- name: AtlasReplayRuns :one
select coalesce(json_agg(d order by d.at), '[]')::json from (
  select r.id, r.user_id as "userId", c.kind as entry, r.status, r.started_at as at, r.finished_at as "finishedAt"
  from runs r join conversations c on c.id = r.conversation_id
  where r.started_at > now() - make_interval(days => @days::int)
  order by r.started_at desc limit 400
) d;

-- name: AtlasReplayTools :one
select coalesce(json_agg(d order by d.at), '[]')::json from (
  select l.run_id as "runId", l.tool, l.label, not l.is_error as ok, l.created_at as at, l.duration_ms as ms
  from audit_logs l
  where l.run_id in (select r.id from runs r where r.started_at > now() - make_interval(days => @days::int)
                     order by r.started_at desc limit 400)
) d;

-- name: AtlasNames :many
-- 回放中出现的所有成员名称（不限于排行靠前的成员）。
select distinct u.id, u.name from runs r join users u on u.id = r.user_id
where r.started_at > now() - make_interval(days => @days::int);
