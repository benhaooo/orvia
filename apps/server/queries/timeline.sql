-- name: TimelineRoots :many
select r.* from runs r where r.tenant_id = @tenant_id and r.conversation_id = @conversation_id and r.merged_into is null
and (sqlc.narg('before')::uuid is null or (r.created_at, r.id) < (
    select b.created_at, b.id from runs b where b.id = sqlc.narg('before') and b.tenant_id = @tenant_id
    and b.conversation_id = @conversation_id
)) order by r.created_at desc, r.id desc limit @page_size;

-- name: TimelineMerged :many
select * from runs where tenant_id = @tenant_id and conversation_id = @conversation_id and merged_into = any(@ids::uuid[])
order by merged_after_seq nulls first, created_at, id;

-- name: TimelineOpen :many
select id, status, started_at from runs where tenant_id = @tenant_id and conversation_id = @conversation_id
and status in ('queued','running') order by created_at, id;

-- name: TimelineMessages :many
select m.run_id, m.seq, m.role,
  jsonb_build_object('content', (select jsonb_agg(b order by ord) from jsonb_array_elements(nullif(m.data->'content','null'::jsonb)) with ordinality as blk(b,ord)
    where m.role in ('assistant','toolResult') and b->>'type' in ('text','toolCall')), 'toolCallId', m.data->'toolCallId',
    'isError', m.data->'isError', 'durationMs', m.data->'durationMs')::jsonb as data
from messages m where m.tenant_id = @tenant_id and m.conversation_id = @conversation_id and m.run_id = any(@ids::uuid[])
order by m.seq;

-- name: TimelineActions :many
select id, run_id, tool_call_id, (payload->'shown')::jsonb as shown, status, detail from pending_actions
where tenant_id = @tenant_id and run_id = any(@ids::uuid[]) order by created_at, id;

-- name: TimelineFiles :many
select run_id, id, name, mime_type, size, version from files
where tenant_id = @tenant_id and conversation_id = @conversation_id and run_id = any(@ids::uuid[]) and delivered
order by created_at, id;
