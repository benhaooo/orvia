-- Startup: one process at a time sets up the database, and fills in data written by earlier versions.

-- name: SetupLock :exec
select pg_advisory_xact_lock(hashtext('orvia:setup'));

-- name: BackfillDirectChatOwners :exec
update conversations c set user_id = (select r.user_id from runs r where r.conversation_id = c.id order by r.created_at limit 1)
where c.kind = 'feishu_p2p' and c.user_id is null;

-- name: FeishuConversationsWithoutEvents :many
select c.id, c.tenant_id from conversations c
where c.kind in ('feishu_p2p', 'feishu_group')
  and not exists (select 1 from events e where e.conversation_id = c.id)
  and exists (select 1 from runs r where r.conversation_id = c.id);

-- name: FinishedRuns :many
select r.id, r.status, r.prompt, r.user_id, u.name as user_name, r.error
from runs r left join users u on u.id = r.user_id
where r.conversation_id = $1 and r.status in ('succeeded', 'failed', 'aborted')
order by r.created_at;

-- name: AssistantTexts :many
select coalesce((select string_agg(b->>'text', '') from jsonb_array_elements(m.data->'content') b where b->>'type' = 'text'), '')::text as text
from messages m where m.run_id = $1 and m.role = 'assistant' order by m.seq;

-- name: InsertRunEvent :exec
-- An event dated like its run.
insert into events (tenant_id, conversation_id, run_id, type, data, created_at)
select @tenant_id, @conversation_id, r.id, @type, @data, r.created_at from runs r where r.id = @run_id;
