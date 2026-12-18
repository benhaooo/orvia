-- name: Conversation :one
select * from conversations where id = $1;

-- name: ActiveConversation :one
select * from conversations where id = $1 and deleted_at is null;

-- name: OwnConversations :many
select * from conversations
where user_id = $1 and kind in ('web', 'feishu_p2p', 'scheduled') and deleted_at is null
order by updated_at desc limit 200;

-- name: GroupConversations :many
select * from conversations where kind = 'feishu_group' and deleted_at is null;

-- name: GroupMember :one
select ch.app_id, e.external_id
from channels ch join external_identities e on e.provider = 'feishu' and e.app_id = ch.app_id and e.user_id = @user_id
where ch.id = @channel_id;

-- name: HasRunInConversation :one
select exists (select 1 from runs where conversation_id = $1 and user_id = $2);

-- name: EnabledFeishuChannels :many
select id, agent_id, app_id from channels where type = 'feishu' and enabled;

-- name: EnsureGroupConversation :exec
-- 将 updated_at 设为 epoch（1970-01-01），使尚未产生对话的群排在有活跃记录的群之后。
insert into conversations (agent_id, channel_id, kind, external_id, title, updated_at)
values ($1, $2, 'feishu_group', $3, $4, to_timestamp(0))
on conflict (channel_id, external_id) do nothing;

-- name: UpsertFeishuConversation :one
insert into conversations (agent_id, channel_id, kind, external_id, user_id) values ($1, $2, $3, $4, $5)
on conflict (channel_id, external_id) do update set updated_at = now()
returning id, agent_id, title;

-- name: CreateConversation :one
insert into conversations (agent_id, kind, user_id, title) values ($1, $2, $3, $4) returning *;

-- name: OwnWebConversation :one
select id from conversations where id = $1 and user_id = $2 and kind = 'web' and deleted_at is null;

-- name: SetConversationTitle :exec
update conversations set title = $2 where id = $1;

-- name: FirstRunPrompt :one
select prompt from runs where conversation_id = $1 order by created_at, id limit 1;

-- name: ReplaceDraftTitle :execrows
-- 只替换发第一条消息时写入的截取标题；员工期间改过名或删了对话则不动。
update conversations set title = @title
where id = @id and title = @draft and deleted_at is null;

-- name: TouchConversation :exec
update conversations set updated_at = now() where id = $1;

-- name: DeleteConversation :exec
update conversations set deleted_at = now() where id = $1;

-- name: BusyConversations :many
select distinct conversation_id from runs where conversation_id = any(@ids::uuid[]) and status in ('queued', 'running');

-- name: InsertEvent :one
insert into live_events (conversation_id, run_id, type, data) values ($1, $2, $3, $4) returning id;

-- name: EventsAfter :many
select id, type, run_id, data, created_at from live_events where conversation_id = @conversation_id and id > @id order by id;

-- name: Notify :exec
select pg_notify(@channel::text, @payload::text);

-- name: LockLiveStream :exec
-- 同一会话按提交顺序分配事件 ID，否则快照游标会跨过尚未提交的较小 ID。
select pg_advisory_xact_lock(hashtextextended(@conversation_id::text, 1));

-- name: LatestLiveEventID :one
select coalesce(max(id), 0)::bigint from live_events where conversation_id = @conversation_id;

-- name: HasLiveCursor :one
select exists(select 1 from live_events where conversation_id = @conversation_id and id = @id);

-- name: LiveEventsForRuns :many
select run_id, type, data, id from live_events where conversation_id = @conversation_id
and run_id = any(@ids::uuid[]) and type in ('text','tool_start','outputs') order by id;

-- name: DeleteExpiredLiveEvents :execrows
delete from live_events where created_at < now() - interval '1 hour';
