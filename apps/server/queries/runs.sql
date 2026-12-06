-- Runs, the agent's message history, audit, and confirmations.

-- name: InsertRun :one
insert into runs (tenant_id, conversation_id, agent_id, user_id, prompt, source, external_message_id)
values ($1, $2, $3, $4, $5, $6, $7) returning id;

-- name: InsertFeishuRun :one
-- A redelivered Feishu event carries the same message id and inserts nothing.
insert into runs (tenant_id, conversation_id, agent_id, user_id, prompt, source, external_message_id, status, error)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9)
on conflict (external_message_id) do nothing
returning id;

-- name: Run :one
select id, tenant_id, conversation_id, agent_id, user_id, status, prompt, source from runs where id = $1;

-- name: UserRun :one
select tenant_id, conversation_id, status, merged_into from runs where id = $1 and user_id = $2;

-- name: AbortQueuedRun :execrows
update runs set status = 'aborted', finished_at = now() where id = $1 and status = 'queued';

-- name: StartRun :exec
update runs set status = 'running', started_at = now() where id = $1;

-- name: FailRun :exec
update runs set status = 'failed', error = $2, finished_at = now() where id = $1;

-- name: FinishRun :exec
update runs set status = $2, error = $3, usage = $4, finished_at = now() where id = $1;

-- name: TryLockConversation :one
-- Session-level lock: runs of one conversation go one at a time. False when another worker holds it. Release with
-- UnlockConversation on the same connection.
select pg_try_advisory_lock(hashtextextended(@conversation_id::text, 0));

-- name: UnlockConversation :exec
select pg_advisory_unlock(hashtextextended(@conversation_id::text, 0));

-- name: NextConversationRun :one
-- What a worker holding the conversation's lock does next: first a run left "running" by a worker that died (no
-- live worker can be running it without the lock), then the oldest queued one.
select id from runs where conversation_id = $1 and status in ('queued', 'running')
order by status = 'running' desc, created_at
limit 1;

-- name: MergeQueuedRuns :many
-- Takes the same person's queued messages in the conversation into the run going on (never a scheduled run's).
update runs set status = 'merged', merged_into = @lead_id, started_at = now(), finished_at = now()
where conversation_id = @conversation_id and status = 'queued' and user_id = @user_id and id <> @lead_id
  and source ->> 'type' <> 'scheduled'
returning id, prompt, source, created_at;

-- name: LatestCompaction :one
select seq, data from messages where conversation_id = $1 and role = 'compaction' order by seq desc limit 1;

-- name: ConversationMessagesFrom :many
select seq, data from messages where conversation_id = $1 and seq >= @from_seq::int order by seq;

-- name: UpdateMessageData :exec
-- A stored message whose content changed (old pictures taken out of the context).
update messages set data = @data where conversation_id = @conversation_id and seq = @seq;

-- name: InsertMessage :exec
insert into messages (tenant_id, conversation_id, run_id, seq, role, user_id, data) values ($1, $2, $3, $4, $5, $6, $7);

-- name: InsertAudit :exec
insert into audit_logs (tenant_id, run_id, user_id, agent_id, tool, args, output, is_error, duration_ms)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: CreatePendingAction :one
insert into pending_actions (tenant_id, run_id, user_id, kind, payload) values ($1, $2, $3, $4, $5) returning id;

-- name: PendingAction :one
select user_id, status, payload from pending_actions where id = $1;

-- name: DecidePendingAction :execrows
update pending_actions set status = $2, decided_at = now() where id = $1 and status = 'pending';

-- name: SetPendingActionStatus :exec
update pending_actions set status = $2 where id = $1;
