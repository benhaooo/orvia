-- name: CountUserTasks :one
select count(*)::int from scheduled_tasks where user_id = $1 and deleted_at is null;

-- name: CreateTask :one
insert into scheduled_tasks (tenant_id, user_id, agent_id, name, prompt, cron, timezone, target, conversation_id, next_run_at)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
returning *;

-- name: UserTasks :many
select * from scheduled_tasks where user_id = $1 and deleted_at is null order by created_at desc;

-- name: TenantTasks :many
select sqlc.embed(t), u.name as owner_name
from scheduled_tasks t join users u on u.id = t.user_id
where t.tenant_id = $1 and t.deleted_at is null
order by t.created_at desc;

-- name: TenantTask :one
select * from scheduled_tasks where id = $1 and tenant_id = $2 and deleted_at is null;

-- name: TaskByID :one
-- 包含已软删除的任务：已触发运行的定时任务仍需上报执行结果。
select * from scheduled_tasks where id = $1;

-- name: SetTaskEnabled :exec
update scheduled_tasks set enabled = $2, next_run_at = $3, updated_at = now() where id = $1;

-- name: DeleteTask :exec
update scheduled_tasks set deleted_at = now(), enabled = false where id = $1;

-- name: RecordTaskResult :exec
update scheduled_tasks set last_run_at = now(), last_status = $2 where id = $1;

-- name: NextDueTask :one
-- 定时任务以创建人的权限运行：创建人被停用后不再触发。
select t.* from scheduled_tasks t
where t.enabled and t.deleted_at is null and t.next_run_at <= now()
  and exists (select 1 from users u where u.id = t.user_id and u.status = 'active')
order by t.next_run_at limit 1
for update of t skip locked;

-- name: DisableUserTasks :exec
update scheduled_tasks set enabled = false, updated_at = now() where user_id = $1 and enabled and deleted_at is null;

-- name: SetTaskNextRun :exec
update scheduled_tasks set next_run_at = $2 where id = $1;

-- name: TasksWithoutNextRun :many
select id, cron, timezone from scheduled_tasks where next_run_at is null and deleted_at is null;
