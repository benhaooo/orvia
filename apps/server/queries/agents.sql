-- Agents.

-- name: Agents :many
select * from agents where tenant_id = $1 order by created_at;

-- name: AgentSummaries :many
select id, name, description from agents where tenant_id = $1 order by created_at;

-- name: TenantAgent :one
select id, name from agents where id = $1 and tenant_id = $2;

-- name: FirstAgent :one
select id, name from agents where tenant_id = $1 order by created_at limit 1;

-- name: AgentByID :one
select * from agents where id = $1;

-- name: CreateAgent :one
insert into agents (tenant_id, name, description, system_prompt, tools, model) values ($1, $2, $3, $4, $5, $6) returning *;

-- name: UpdateAgent :one
-- Fields left null keep their value; the model is replaced (also by null) only when set_model is true.
update agents set
  name = coalesce(sqlc.narg('name'), name),
  description = coalesce(sqlc.narg('description'), description),
  system_prompt = coalesce(sqlc.narg('system_prompt'), system_prompt),
  tools = coalesce(sqlc.narg('tools')::jsonb, tools),
  model = case when @set_model::bool then sqlc.narg('model')::jsonb else model end,
  updated_at = now()
where id = @id and tenant_id = @tenant_id
returning *;
