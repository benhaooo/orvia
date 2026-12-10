-- name: ModelServices :many
-- 不返回 credential：密钥只在 ResolveModel 和测试连接时解密使用。
select id, name, provider, api, base_url, (credential is not null)::bool as has_key, enabled
from model_services where tenant_id = $1 order by created_at;

-- name: ModelList :many
select m.id, m.service_id, m.name, m.model, m.vision, m.context_window, m.compact_limit, m.max_output, m.price, m.is_default, m.enabled,
  (select count(*) from agents a where a.model_id = m.id)::int as used_by
from models m where m.tenant_id = $1 order by m.created_at;

-- name: ModelService :one
select * from model_services where id = $1 and tenant_id = $2;

-- name: HasModelServices :one
select exists (select 1 from model_services where tenant_id = $1)::bool;

-- name: CreateModelService :one
insert into model_services (tenant_id, name, provider, api, base_url, credential)
values ($1, $2, $3, $4, $5, sqlc.narg('credential')) returning id;

-- name: UpdateModelService :exec
-- set_credential 为 false 时保留原密钥。
update model_services set name = @name, provider = @provider, api = @api, base_url = @base_url, enabled = @enabled,
  credential = case when @set_credential::bool then sqlc.narg('credential') else credential end,
  updated_at = now()
where id = @id and tenant_id = @tenant_id;

-- name: ServiceInUse :one
-- 该服务下有默认模型，或有智能体引用其中的模型。
select exists (
  select 1 from models m where m.service_id = $1
    and (m.is_default or exists (select 1 from agents a where a.model_id = m.id))
)::bool;

-- name: DeleteServiceModels :exec
delete from models where service_id = $1;

-- name: DeleteModelService :execrows
delete from model_services where id = $1 and tenant_id = $2;

-- name: TenantModel :one
select * from models where id = $1 and tenant_id = $2;

-- name: CreateModel :one
insert into models (tenant_id, service_id, name, model, vision, context_window, compact_limit, max_output, price)
values ($1, $2, $3, $4, $5, sqlc.narg('context_window'), sqlc.narg('compact_limit'), sqlc.narg('max_output'), sqlc.narg('price'))
returning id;

-- name: UpdateModel :exec
update models set name = @name, model = @model, vision = @vision, context_window = sqlc.narg('context_window'),
  compact_limit = sqlc.narg('compact_limit'), max_output = sqlc.narg('max_output'), price = sqlc.narg('price'),
  enabled = @enabled, updated_at = now()
where id = @id and tenant_id = @tenant_id;

-- name: ModelInUse :one
select (m.is_default or exists (select 1 from agents a where a.model_id = m.id))::bool from models m where m.id = $1;

-- name: DeleteModel :execrows
delete from models where id = $1 and tenant_id = $2;

-- name: ClearDefaultModel :exec
update models set is_default = false where tenant_id = $1 and is_default;

-- name: SetDefaultModel :execrows
update models set is_default = true where id = $1 and tenant_id = $2;

-- name: ResolveModel :one
-- model_id 为 null 时取默认模型。
select m.id, m.name, m.model, m.vision, m.context_window, m.compact_limit, m.max_output, m.price, m.enabled,
  s.id as service_id, s.name as service_name, s.provider, s.api, s.base_url, s.credential, s.enabled as service_enabled
from models m join model_services s on s.id = m.service_id
where m.tenant_id = @tenant_id
  and case when sqlc.narg('model_id')::uuid is null then m.is_default else m.id = sqlc.narg('model_id')::uuid end;
