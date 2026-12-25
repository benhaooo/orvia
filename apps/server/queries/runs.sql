-- name: LockConversation :one
-- 开始执行、接收追加的消息和停止都先锁住会话这一行，三者一个接一个进行。
-- 用 no key update：for update 会挡住引用这一行的插入（消息、推送），和推送的咨询锁互相等待。
select * from conversations where id = $1 for no key update;

-- name: StartRun :one
insert into runs (id, conversation_id, agent_id, user_id, status) values ($1, $2, $3, $4, 'running') returning *;

-- name: RunningRun :one
select * from runs where conversation_id = $1 and status = 'running';

-- name: FailRun :one
update runs set status = 'failed', error = $2, user_error = $3, finished_at = now() where id = $1 and status = 'running' returning *;

-- name: FinishRun :one
update runs set status = $2, error = $3, usage = $4, user_error = $5, finished_at = now() where id = $1 and status = 'running' returning *;

-- name: SetDeliveryError :exec
update runs set delivery_error = $2 where id = $1;

-- name: TryLockConversation :one
-- 会话级咨询锁：同一会话同时只有一个任务在处理。已被别的任务持有时返回 false。要在同一数据库连接上调用 UnlockConversation 释放。
select pg_try_advisory_lock(hashtextextended(@conversation_id::text, 0));

-- name: UnlockConversation :exec
select pg_advisory_unlock(hashtextextended(@conversation_id::text, 0));

-- name: UnfinishedConversations :many
select conversation_id from runs where status = 'running'
union
select conversation_id from user_messages where status = 'pending';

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
insert into audit_logs (run_id, user_id, agent_id, tool, label, summary, connector_id, args, output, is_error, duration_ms)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11);

-- name: CreatePendingAction :one
insert into pending_actions (run_id, user_id, kind, payload, tool_call_id) values ($1, $2, $3, $4, $5) returning id;

-- name: PendingAction :one
select user_id, status, payload from pending_actions where id = $1;

-- name: DecidePendingAction :execrows
update pending_actions set status = $2, decided_at = now() where id = $1 and status = 'pending';

-- name: SetPendingActionStatus :execrows
update pending_actions set status = $2, detail = $3 where id = $1 and status = 'confirmed';
