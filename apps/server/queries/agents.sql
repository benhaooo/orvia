-- name: Agents :many
select * from agents order by created_at;

-- name: AgentSummaries :many
select id, name, description, persona from agents order by created_at;

-- name: AgentRef :one
select id, name from agents where id = $1;

-- name: AgentByID :one
select * from agents where id = $1;

-- name: CreateAgent :one
insert into agents (name, description, system_prompt, tools, model_id, skills, computer, max_turns, persona)
values ($1, $2, $3, $4, sqlc.narg('model_id'), $5, $6, $7, $8) returning *;

-- name: UpdateAgent :one
-- 为 null 的字段保留原值；仅当 set_model / set_skills / set_computer 为 true 时，才替换 model_id、skills、computer（允许置为 null）。
update agents set
  name = coalesce(sqlc.narg('name'), name),
  description = coalesce(sqlc.narg('description'), description),
  system_prompt = coalesce(sqlc.narg('system_prompt'), system_prompt),
  tools = coalesce(sqlc.narg('tools')::jsonb, tools),
  max_turns = coalesce(sqlc.narg('max_turns')::int, max_turns),
  persona = coalesce(sqlc.narg('persona')::jsonb, persona),
  model_id = case when @set_model::bool then sqlc.narg('model_id')::uuid else model_id end,
  skills = case when @set_skills::bool then sqlc.narg('skills')::jsonb else skills end,
  computer = case when @set_computer::bool then sqlc.narg('computer')::jsonb else computer end,
  updated_at = now()
where id = @id
returning *;

-- name: HasAgents :one
select exists (select 1 from agents)::bool;

-- name: GiveToolsUnlessAny :exec
-- 智能体一个 @any_of 里的工具都没有时，给它加上 @names。
update agents set tools = tools || to_jsonb(@names::text[]), updated_at = now()
where id = @id and not (tools ?| @any_of::text[]);
