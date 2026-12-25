-- name: InsertRun :one
insert into runs (conversation_id, agent_id, user_id, prompt, source, external_message_id)
values ($1, $2, $3, $4, $5, $6) returning *;

-- name: InsertFeishuRun :one
-- 飞书事件重投会携带相同的 message_id，此时忽略冲突不重复插入。
insert into runs (conversation_id, agent_id, user_id, prompt, source, external_message_id, status, error)
values ($1, $2, $3, $4, $5, $6, $7, $8)
on conflict (external_message_id) do nothing
returning *;

-- name: Run :one
select * from runs where id = $1;

-- name: LockConversationRow :exec
-- 开始执行、并入新消息和停止都先锁住会话这一行，三者一个接一个进行。
-- 用 no key update：for update 会挡住引用这一行的插入（消息、推送），和推送的咨询锁互相等待。
select 1 from conversations where id = $1 for no key update;

-- name: RunningRun :one
select * from runs where conversation_id = $1 and status = 'running';

-- name: CancelQueuedRuns :many
update runs set status = 'aborted', finished_at = now()
where conversation_id = $1 and user_id = $2 and status = 'queued'
returning *;

-- name: StartRun :one
-- 只启动仍在排队的 run：取到它之后、启动之前，用户可能已经停止了它。
update runs set status = 'running', started_at = now() where id = $1 and status = 'queued' returning *;

-- name: FailRun :one
update runs set status = 'failed', error = $2, user_error = $3, finished_at = now() where id = $1 and status in ('queued', 'running') returning *;

-- name: FinishRun :one
update runs set status = $2, error = $3, usage = $4, user_error = $5, finished_at = now() where id = $1 and status = 'running' returning *;

-- name: TryLockConversation :one
-- 会话级咨询锁：确保同一对话的 run 串行执行。若已被其他 worker 持有则返回 false，需在同一数据库连接上调用 UnlockConversation 释放。
select pg_try_advisory_lock(hashtextextended(@conversation_id::text, 0));

-- name: UnlockConversation :exec
select pg_advisory_unlock(hashtextextended(@conversation_id::text, 0));

-- name: NextConversationRun :one
-- 持有对话锁的 worker 下一步要处理的 run：优先接管异常退出 worker 遗留的 running 状态记录（无锁状态下不可能有存活 worker 在跑它），其次取最早入队的记录。
select id from runs where conversation_id = $1 and status in ('queued', 'running')
order by status = 'running' desc, created_at
limit 1;

-- name: RunningRuns :many
select id from runs where status = 'running';

-- name: MergeQueuedRuns :many
-- 将同一用户在当前对话中排队的消息合并进正在执行的 run（定时任务触发的 run 不参与合并）。
update runs set status = 'merged', merged_into = @lead_id, merged_after_seq = @after_seq::int, started_at = now(), finished_at = now()
where conversation_id = @conversation_id and status = 'queued' and user_id = @user_id and id <> @lead_id
  and source ->> 'type' <> 'scheduled'
returning *;

-- name: LatestCompaction :one
select seq, data from messages where conversation_id = $1 and role = 'compaction' order by seq desc limit 1;

-- name: ConversationMessagesFrom :many
select seq, data from messages where conversation_id = $1 and seq >= @from_seq::int order by seq;

-- name: AdvanceImagePrunedBefore :execrows
-- 图片水位线只前移，不会后退。
update conversations set image_pruned_before_seq = greatest(image_pruned_before_seq, @before_seq::int)
where id = @id;

-- name: InsertMessage :exec
insert into messages (conversation_id, run_id, seq, role, user_id, data) values ($1, $2, $3, $4, $5, $6);

-- name: InsertAudit :exec
insert into audit_logs (run_id, user_id, agent_id, tool, args, output, is_error, duration_ms)
values ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: CreatePendingAction :one
insert into pending_actions (run_id, user_id, kind, payload, tool_call_id) values ($1, $2, $3, $4, $5) returning id;

-- name: PendingAction :one
select user_id, status, payload from pending_actions where id = $1;

-- name: DecidePendingAction :execrows
update pending_actions set status = $2, decided_at = now() where id = $1 and status = 'pending';

-- name: SetPendingActionStatus :execrows
update pending_actions set status = $2, detail = $3 where id = $1 and status = 'confirmed';
