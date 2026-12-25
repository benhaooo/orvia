-- name: Agents :many
select sqlc.embed(a), array(select t.tool from agent_tools t where t.agent_id = a.id order by t.tool)::text[] as tools
from agents a order by a.created_at;

-- name: AgentSummaries :many
select id, name, description, persona from agents order by created_at;

-- name: AgentRef :one
select id, name from agents where id = $1;

-- name: AgentByID :one
select * from agents where id = $1;

-- name: AgentTools :many
select tool from agent_tools where agent_id = $1 order by tool;

-- name: CreateAgent :one
insert into agents (name, description, system_prompt, model_id, skills, computer_enabled, web_search, visuals, computer, max_turns, persona)
values (@name, @description, @system_prompt, sqlc.narg('model_id'), @skills, @computer_enabled, @web_search, @visuals, @computer, @max_turns, @persona)
returning *;

-- name: UpdateAgent :one
-- 为 null 的字段保留原值；仅当 set_model / set_skills / set_computer 为 true 时，才替换 model_id、skills、computer（允许置为 null）。
update agents set
  name = coalesce(sqlc.narg('name'), name),
  description = coalesce(sqlc.narg('description'), description),
  system_prompt = coalesce(sqlc.narg('system_prompt'), system_prompt),
  computer_enabled = coalesce(sqlc.narg('computer_enabled')::bool, computer_enabled),
  web_search = coalesce(sqlc.narg('web_search')::bool, web_search),
  visuals = coalesce(sqlc.narg('visuals')::bool, visuals),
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

-- name: ClearAgentTools :exec
delete from agent_tools where agent_id = $1;

-- name: AddAgentTools :execrows
-- own 是通用工具和飞书工具，external 是连接器工具。没有这个连接器工具时跳过，所以调用方要核对行数。
insert into agent_tools (agent_id, tool, connector_id)
select @agent_id::uuid, unnest(@own::text[]), null::uuid
union all
select @agent_id::uuid, key, connector_id from connector_tools where key = any(@external::text[]);

-- name: AddAgentToolsUnlessAny :exec
-- 智能体一个 @any_of 里的工具都没有时，给它加上 @tools。
insert into agent_tools (agent_id, tool)
select @agent_id::uuid, unnest(@tools::text[])
where not exists (select 1 from agent_tools where agent_id = @agent_id::uuid and tool = any(@any_of::text[]));
