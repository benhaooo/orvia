-- 管理后台全景图（Atlas）：统计一段时间内各入口的成员活跃情况及 Agent 访问的资源。
-- 入口类型（entry）的判定逻辑需与 runs.EntryOf 保持一致。
-- 已合并到其他回复中的消息（status = 'merged'）不计入统计，因为它们没有单独的回复。

-- name: AtlasTotals :one
select count(*)::int as runs, count(distinct r.user_id)::int as users,
       coalesce(sum((r.usage->>'totalTokens')::bigint), 0)::bigint as tokens
from runs r where r.tenant_id = @tenant_id and r.created_at > now() - make_interval(days => @days::int) and r.status <> 'merged';

-- name: ActiveMembers :one
select count(*)::int from users where tenant_id = $1 and status = 'active';

-- name: AtlasPeople :one
select coalesce(json_agg(d order by d.runs desc, d.last desc), '[]')::json from (
  select u.id, u.name, u.avatar_url as "avatarUrl", count(*)::int as runs, max(r.created_at) as last
  from runs r join users u on u.id = r.user_id
  where r.tenant_id = @tenant_id and r.created_at > now() - make_interval(days => @days::int) and r.status <> 'merged'
  group by u.id order by runs desc, max(r.created_at) desc limit 12
) d;

-- name: AtlasFlows :many
select r.user_id, (case when r.source->>'type' = 'scheduled' then 'scheduled' when r.source->>'type' = 'web' then 'web'
         when c.kind = 'feishu_group' then 'feishu_group' else 'feishu_p2p' end)::text as entry,
       count(*)::int as runs
from runs r join conversations c on c.id = r.conversation_id
where r.tenant_id = @tenant_id and r.created_at > now() - make_interval(days => @days::int) and r.status <> 'merged'
group by 1, 2;

-- name: AtlasReplayRuns :one
select coalesce(json_agg(d order by d.at), '[]')::json from (
  select r.id, r.user_id as "userId",
         case when r.source->>'type' = 'scheduled' then 'scheduled' when r.source->>'type' = 'web' then 'web'
              when c.kind = 'feishu_group' then 'feishu_group' else 'feishu_p2p' end as entry,
         r.status, r.created_at as at, r.finished_at as "finishedAt"
  from runs r join conversations c on c.id = r.conversation_id
  where r.tenant_id = @tenant_id and r.created_at > now() - make_interval(days => @days::int) and r.status <> 'merged'
  order by r.created_at desc limit 400
) d;

-- name: AtlasReplayTools :one
select coalesce(json_agg(d order by d.at), '[]')::json from (
  select l.run_id as "runId", l.tool, not l.is_error as ok, l.created_at as at, l.duration_ms as ms
  from audit_logs l
  where l.run_id in (select r.id from runs r where r.tenant_id = @tenant_id and r.created_at > now() - make_interval(days => @days::int) and r.status <> 'merged'
                     order by r.created_at desc limit 400)
) d;

-- name: AtlasNames :many
-- 回放中出现的所有成员名称（不限于排行靠前的成员）。
select distinct u.id, u.name from runs r join users u on u.id = r.user_id
where r.tenant_id = @tenant_id and r.created_at > now() - make_interval(days => @days::int) and r.status <> 'merged';
