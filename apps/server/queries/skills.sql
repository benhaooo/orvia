-- name: Skills :many
select id, name, description, license, source, source_url, path, ref, size, files, enabled, profile, created_at, updated_at
from skills order by name;

-- name: SkillByName :one
select id, name, description, license, source, source_url, path, ref, size, files, enabled, profile, created_at, updated_at
from skills where name = $1;

-- name: EnabledSkillArchives :many
select name, description, archive from skills where enabled order by name;

-- name: SkillSource :one
select id, name, source, source_url, path from skills where id = $1;

-- name: UpsertSkill :one
insert into skills (name, description, license, source, source_url, path, ref, archive, size, files, created_by)
values (@name, @description, @license, @source, @source_url, @path, @ref, @archive, @size, @files, sqlc.narg('created_by'))
on conflict (name) do update set description = excluded.description, license = excluded.license,
  source = excluded.source, source_url = excluded.source_url, path = excluded.path, ref = excluded.ref,
  archive = excluded.archive, size = excluded.size, files = excluded.files, updated_at = now()
returning id;

-- name: SetSkillProfile :execrows
update skills set profile = @profile where name = @name;

-- name: SetSkillProfileIfEmpty :execrows
-- 仅当 profile 为空时写入，避免覆盖管理员在此期间手动修改的内容。
update skills set profile = @profile where name = @name and profile is null;

-- name: SkillsWithoutProfile :many
select name, source_url from skills where profile is null order by created_at;

-- name: SetSkillEnabled :execrows
update skills set enabled = @enabled, updated_at = now() where id = @id;

-- name: DeleteSkill :execrows
delete from skills where id = $1;

-- name: SkillArchive :one
select id, archive from skills where name = $1;

-- name: ComputerAgents :many
-- 查询启用了 computer 工具的 Agent 及其可用技能列表（skills 为 null 表示可使用全部已启用技能）。
select id, name, skills from agents where tools ? 'computer' order by created_at;

-- name: LockComputerAgents :many
-- 同上，用于批量更新技能列表时加锁。由于只修改 skills 字段，采用较轻量的 for no key update 锁：既能防止管理员并发覆盖，又不阻塞指向这些 Agent 的新对话与 run 插入。
select id, name, skills from agents where tools ? 'computer' order by created_at for no key update;

-- name: SetAgentSkills :exec
update agents set skills = $2, updated_at = now() where id = $1;

-- name: SkillUses :many
select n.name::text as name, count(distinct a.run_id)::int as runs
from audit_logs a cross join unnest(@names::text[]) as n(name)
where a.created_at > now() - make_interval(days => @days::int) and a.tool in ('view', 'bash')
  and strpos(coalesce(a.args->>'path', a.args->>'file_path', a.args->>'command', ''), '/skills/' || n.name || '/') > 0
group by n.name;

-- name: RecentSkillUses :many
select r.id as run_id, r.created_at, r.conversation_id, coalesce(c.title, '')::text as title,
  coalesce(u.name, '')::text as user_name, coalesce(ag.name, '')::text as agent_name
from runs r
left join conversations c on c.id = r.conversation_id
left join users u on u.id = r.user_id
left join agents ag on ag.id = r.agent_id
where r.id in (
  select a.run_id from audit_logs a where a.tool in ('view', 'bash')
    and strpos(coalesce(a.args->>'path', a.args->>'file_path', a.args->>'command', ''), '/skills/' || @name::text || '/') > 0
    and a.created_at > now() - interval '90 days')
order by r.created_at desc limit 20;
