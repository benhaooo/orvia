-- name: CountUserTasks :one
select count(*)::int from scheduled_tasks where user_id = $1 and deleted_at is null;

-- name: CreateTask :one
insert into scheduled_tasks (user_id, agent_id, name, prompt, cron, timezone, deliver_to, chat_id, chat_name, conversation_id, next_run_at)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
returning *;

-- name: Tasks :many
-- 不指定成员时列出全部。r 是任务最近一次的 run，还没运行过时为 null。
select sqlc.embed(t), u.name as owner_name, r.status, r.started_at, r.delivery_error
from scheduled_tasks t
join users u on u.id = t.user_id
left join runs r on r.id = (select id from runs where conversation_id = t.conversation_id order by started_at desc, id desc limit 1)
where t.deleted_at is null and (sqlc.narg('user_id')::uuid is null or t.user_id = sqlc.narg('user_id'))
order by t.created_at desc;

-- name: ActiveTask :one
select * from scheduled_tasks where id = $1 and deleted_at is null;

-- name: TaskOfConversation :one
-- 包含已删除的任务：删除之前触发的 run 照常执行和交付。
select sqlc.embed(t), u.name as owner_name
from scheduled_tasks t join users u on u.id = t.user_id
where t.conversation_id = $1;

-- name: SetTaskEnabled :exec
update scheduled_tasks set enabled = $2, next_run_at = $3, updated_at = now() where id = $1;

-- name: DeleteTask :exec
update scheduled_tasks set deleted_at = now(), enabled = false where id = $1;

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
