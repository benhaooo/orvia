-- Conversations, who may open them, and the UI events they show.

-- name: Conversation :one
select * from conversations where id = $1;

-- name: TenantConversation :one
select * from conversations where id = $1 and tenant_id = $2 and deleted_at is null;

-- name: OwnConversations :many
-- Web conversations, task logs and the Feishu direct chat with the bot.
select * from conversations
where user_id = $1 and kind in ('web', 'feishu_p2p', 'scheduled') and deleted_at is null
order by updated_at desc limit 200;

-- name: GroupConversations :many
select * from conversations where tenant_id = $1 and kind = 'feishu_group' and deleted_at is null;

-- name: GroupMember :one
-- The user's open_id in the app behind a group conversation's channel.
select ch.app_id, e.external_id
from channels ch join external_identities e on e.provider = 'feishu' and e.app_id = ch.app_id and e.user_id = @user_id
where ch.id = @channel_id;

-- name: HasRunInConversation :one
select exists (select 1 from runs where conversation_id = $1 and user_id = $2);

-- name: EnabledTenantFeishuChannels :many
select id, tenant_id, agent_id, app_id from channels where tenant_id = $1 and type = 'feishu' and enabled;

-- name: EnsureGroupConversation :exec
-- updated_at = epoch: sorts below groups with activity.
insert into conversations (tenant_id, agent_id, channel_id, kind, external_id, title, updated_at)
values ($1, $2, $3, 'feishu_group', $4, $5, to_timestamp(0))
on conflict (channel_id, external_id) do nothing;

-- name: UpsertFeishuConversation :one
insert into conversations (tenant_id, agent_id, channel_id, kind, external_id, user_id) values ($1, $2, $3, $4, $5, $6)
on conflict (channel_id, external_id) do update set updated_at = now()
returning id, agent_id, title;

-- name: CreateConversation :one
insert into conversations (tenant_id, agent_id, kind, user_id, title) values ($1, $2, $3, $4, $5) returning *;

-- name: OwnWebConversation :one
select id from conversations where id = $1 and user_id = $2 and kind = 'web' and deleted_at is null;

-- name: SetConversationTitle :exec
update conversations set title = $2 where id = $1;

-- name: TouchConversation :exec
update conversations set updated_at = now() where id = $1;

-- name: DeleteConversation :exec
update conversations set deleted_at = now() where id = $1;

-- name: BusyConversations :many
select distinct conversation_id from runs where conversation_id = any(@ids::uuid[]) and status in ('queued', 'running');

-- name: ToolResult :one
select data from messages where conversation_id = $1 and role = 'toolResult' and data->>'toolCallId' = @call_id::text limit 1;

-- name: InsertEvent :one
insert into events (tenant_id, conversation_id, run_id, type, data) values ($1, $2, $3, $4, $5) returning id;

-- name: EventsAfter :many
select id, type, run_id, data, created_at from events where conversation_id = $1 and id > $2 order by id;

-- name: Notify :exec
select pg_notify(@channel::text, @payload::text);
