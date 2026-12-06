-- Agents.

-- name: Agents :many
select * from agents where tenant_id = $1 order by created_at;

-- name: AgentSummaries :many
select id, name, description, persona from agents where tenant_id = $1 order by created_at;

-- name: TenantAgent :one
select id, name from agents where id = $1 and tenant_id = $2;

-- name: FirstAgent :one
select id, name from agents where tenant_id = $1 order by created_at limit 1;

-- name: AgentByID :one
select * from agents where id = $1;

-- name: CreateAgent :one
insert into agents (tenant_id, name, description, system_prompt, tools, model, skills, computer, max_turns, persona)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10) returning *;

-- name: UpdateAgent :one
-- Fields left null keep their value; the model, the skills and the computer are replaced (also by null) only when
-- set_model / set_skills / set_computer is true.
update agents set
  name = coalesce(sqlc.narg('name'), name),
  description = coalesce(sqlc.narg('description'), description),
  system_prompt = coalesce(sqlc.narg('system_prompt'), system_prompt),
  tools = coalesce(sqlc.narg('tools')::jsonb, tools),
  max_turns = coalesce(sqlc.narg('max_turns')::int, max_turns),
  persona = coalesce(sqlc.narg('persona')::jsonb, persona),
  model = case when @set_model::bool then sqlc.narg('model')::jsonb else model end,
  skills = case when @set_skills::bool then sqlc.narg('skills')::jsonb else skills end,
  computer = case when @set_computer::bool then sqlc.narg('computer')::jsonb else computer end,
  updated_at = now()
where id = @id and tenant_id = @tenant_id
returning *;
