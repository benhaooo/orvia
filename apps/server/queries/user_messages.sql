-- name: AddUserMessage :one
-- 飞书重复投递同一条消息时不再写入，也不返回行。
insert into user_messages (conversation_id, user_id, user_name, text, via, feishu_message_id, attachments, ui, status)
values (@conversation_id, @user_id, @user_name, @text, @via, sqlc.narg('feishu_message_id'),
  coalesce(sqlc.narg('attachments')::jsonb, '[]'), coalesce(sqlc.narg('ui')::jsonb, '[]'), @status)
on conflict (feishu_message_id) do nothing
returning *;

-- name: NextMessage :one
-- 会话里最早的等待消息。
select * from user_messages where conversation_id = $1 and status = 'pending'
order by created_at, id limit 1;

-- name: AcceptMessages :many
-- 把一名成员在会话里等待的消息交给 run。定时任务每次触发单独执行，所以只在它是 first 时才接收。
update user_messages m set status = 'accepted', run_id = @run_id::uuid,
  after_seq = (select coalesce(max(seq), 0) from messages where conversation_id = m.conversation_id)
where m.conversation_id = @conversation_id and m.user_id = @user_id and m.status = 'pending'
  and (m.via <> 'schedule' or m.id = sqlc.narg('first')::uuid)
returning *;

-- name: CancelMessages :many
update user_messages set status = 'cancelled'
where conversation_id = $1 and user_id = $2 and status = 'pending'
returning *;

-- name: SetAttachments :exec
update user_messages set attachments = $2 where id = $1;

-- name: MessagesOfRuns :many
select * from user_messages where run_id = any(@run_ids::uuid[]) order by after_seq, created_at, id;

-- name: InterruptedQuestion :one
-- 一名成员在会话里上一次从飞书提问时，机器人回复的那条消息，不算 run 自己的。
select m.feishu_message_id::text from user_messages m join runs r on r.id = m.run_id
where m.conversation_id = @conversation_id and m.user_id = @user_id and m.run_id <> @run_id and m.feishu_message_id is not null
order by r.started_at desc, m.after_seq, m.created_at, m.id limit 1;

-- name: FirstUserMessage :one
select text, attachments from user_messages where conversation_id = $1 order by created_at, id limit 1;

-- name: HasSpokenIn :one
select exists (select 1 from user_messages where conversation_id = $1 and user_id = $2);

-- name: UnhandledMessages :many
-- 没有 run 处理的消息：等待的和已取消的。只取在这一页的时间范围里发送的，since 和 before（run ID）为 null 时那一头不限。
select m.* from user_messages m
where m.conversation_id = @conversation_id and m.status in ('pending', 'cancelled')
  and (sqlc.narg('since')::timestamptz is null or m.created_at >= sqlc.narg('since'))
  and (sqlc.narg('before')::uuid is null or m.created_at < (
    select r.started_at from runs r where r.id = sqlc.narg('before') and r.conversation_id = @conversation_id))
order by m.created_at, m.id;
