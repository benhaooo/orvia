-- name: TimelineRuns :many
select r.* from runs r where r.conversation_id = @conversation_id
and (sqlc.narg('before')::uuid is null or (r.started_at, r.id) < (
    select b.started_at, b.id from runs b where b.id = sqlc.narg('before')
    and b.conversation_id = @conversation_id
)) order by r.started_at desc, r.id desc limit @page_size;

-- name: TimelineMessages :many
select m.run_id, m.seq, m.role,
  jsonb_build_object('content', (select jsonb_agg(b - 'raw' order by ord) from jsonb_array_elements(nullif(m.data->'content','null'::jsonb)) with ordinality as blk(b,ord)
    where m.role in ('assistant','toolResult') and b->>'type' in ('text','toolCall','serverToolCall','serverToolResult')), 'toolCallId', m.data->'toolCallId',
    'isError', m.data->'isError', 'durationMs', m.data->'durationMs')::jsonb as data
from messages m where m.conversation_id = @conversation_id and m.run_id = any(@ids::uuid[])
order by m.seq;

-- name: TimelineActions :many
select id, run_id, tool_call_id, (payload->'shown')::jsonb as shown, status, detail from pending_actions
where run_id = any(@ids::uuid[]) order by created_at, id;

-- name: TimelineFiles :many
select run_id, id, name, mime_type, size, version from files
where conversation_id = @conversation_id and run_id = any(@ids::uuid[]) and delivered
order by created_at, id;

-- name: PushesOfRun :many
select type, data from live_events where conversation_id = @conversation_id and run_id = @run_id order by id;
