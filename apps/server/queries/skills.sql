-- Installed skills.

-- name: TenantSkills :many
-- Without their archives.
select id, name, description, license, source, source_url, path, ref, size, files, enabled, profile, created_at, updated_at
from skills where tenant_id = $1 order by name;

-- name: TenantSkill :one
-- One skill, without its archive.
select id, name, description, license, source, source_url, path, ref, size, files, enabled, profile, created_at, updated_at
from skills where tenant_id = $1 and name = $2;

-- name: EnabledSkillArchives :many
select name, description, archive from skills where tenant_id = $1 and enabled order by name;

-- name: SkillSource :one
select id, name, source, source_url, path from skills where id = $1 and tenant_id = $2;

-- name: UpsertSkill :one
insert into skills (tenant_id, name, description, license, source, source_url, path, ref, archive, size, files, created_by)
values (@tenant_id, @name, @description, @license, @source, @source_url, @path, @ref, @archive, @size, @files, sqlc.narg('created_by'))
on conflict (tenant_id, name) do update set description = excluded.description, license = excluded.license,
  source = excluded.source, source_url = excluded.source_url, path = excluded.path, ref = excluded.ref,
  archive = excluded.archive, size = excluded.size, files = excluded.files, updated_at = now()
returning id;

-- name: SetSkillProfile :execrows
update skills set profile = @profile where tenant_id = @tenant_id and name = @name;

-- name: SetSkillProfileIfEmpty :execrows
-- A written profile is stored only while there is none: an admin's edit made meanwhile stays.
update skills set profile = @profile where tenant_id = @tenant_id and name = @name and profile is null;

-- name: SkillsWithoutProfile :many
select tenant_id, name, source_url from skills where profile is null order by created_at;

-- name: SetSkillEnabled :execrows
update skills set enabled = @enabled, updated_at = now() where id = @id and tenant_id = @tenant_id;

-- name: DeleteSkill :execrows
delete from skills where id = $1 and tenant_id = $2;

-- name: AgentSkills :one
select skills from agents where id = $1;

-- name: SkillArchive :one
select id, archive from skills where tenant_id = $1 and name = $2;

-- name: ComputerAgents :many
-- Agents with the computer switched on, and the skills each may use (null = every enabled skill).
select id, name, skills from agents where tenant_id = $1 and tools ? 'computer' order by created_at;

-- name: LockComputerAgents :many
-- The same, locked for changing their skill lists together. Only skills changes, so the weaker no-key lock: it
-- still keeps two admins from undoing each other, and lets new conversations and runs that point at these agents
-- go in meanwhile.
select id, name, skills from agents where tenant_id = $1 and tools ? 'computer' order by created_at for no key update;

-- name: SetAgentSkills :exec
update agents set skills = $3, updated_at = now() where id = $1 and tenant_id = $2;

-- name: SkillUses :many
-- Runs in the last @days days that read a skill's files (through view, or a command naming its folder), per skill.
select n.name::text as name, count(distinct a.run_id)::int as runs
from audit_logs a cross join unnest(@names::text[]) as n(name)
where a.tenant_id = @tenant_id and a.created_at > now() - make_interval(days => @days::int) and a.tool in ('view', 'bash')
  and strpos(coalesce(a.args->>'path', a.args->>'file_path', a.args->>'command', ''), '/skills/' || n.name || '/') > 0
group by n.name;

-- name: RecentSkillUses :many
-- The latest runs that read a skill's files.
select r.id as run_id, r.created_at, r.conversation_id, coalesce(c.title, '')::text as title,
  coalesce(u.name, '')::text as user_name, coalesce(ag.name, '')::text as agent_name
from runs r
left join conversations c on c.id = r.conversation_id
left join users u on u.id = r.user_id
left join agents ag on ag.id = r.agent_id
where r.tenant_id = @tenant_id and r.id in (
  select a.run_id from audit_logs a where a.tenant_id = @tenant_id and a.tool in ('view', 'bash')
    and strpos(coalesce(a.args->>'path', a.args->>'file_path', a.args->>'command', ''), '/skills/' || @name::text || '/') > 0
    and a.created_at > now() - interval '90 days')
order by r.created_at desc limit 20;
