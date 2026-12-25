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

-- name: CreateConfirmation :one
insert into confirmations (run_id, after_call_id, items) values ($1, $2, $3) returning id;

-- name: Confirmation :one
select c.status, c.items, r.user_id from confirmations c join runs r on r.id = c.run_id where c.id = $1;

-- name: DecideConfirmation :execrows
update confirmations set status = $2, decided_at = now() where id = $1 and status = 'pending';

-- name: SaveConfirmationResults :execrows
update confirmations set status = $2, items = $3 where id = $1 and status = 'confirmed';

-- name: CancelConfirmations :many
update confirmations set status = 'cancelled', decided_at = now() where run_id = $1 and status = 'pending' returning id, status, items;

-- name: BlockRun :execrows
-- 在告诉员工要授权之前写入：他可能在 run 结束之前就授权好了。
update runs set blocked_on = @targets::text[] where id = @id and status = 'running';

-- name: BlockedRuns :many
-- 等成员授权 target 的 run。停下超过 30 分钟的不再接着回答。
select id, conversation_id from runs
where user_id = @user_id and @target::text = any(blocked_on) and coalesce(finished_at, now()) > now() - interval '30 minutes'
order by started_at;

-- name: UnblockRun :execrows
update runs set blocked_on = nullif(array_remove(blocked_on, @target::text), '{}') where id = @id and @target::text = any(blocked_on);

-- name: ReadyToResume :one
-- 等授权的 run 能不能接着回答：已经结束，也都授权了，之后会话里没有别的 run 和等待的消息。定时任务不接着回答，员工可以再运行一次。
select r.conversation_id, r.user_id from runs r join conversations c on c.id = r.conversation_id
where r.id = $1 and r.blocked_on is null and r.status = 'succeeded'
  and c.kind <> 'scheduled' and c.deleted_at is null
  and not exists (select 1 from runs later where later.conversation_id = r.conversation_id and later.started_at > r.started_at)
  and not exists (select 1 from user_messages m where m.conversation_id = r.conversation_id and m.status = 'pending');
