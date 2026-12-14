-- +goose Up
drop table events;

create unlogged table live_events (
    id bigserial primary key not null,
    tenant_id uuid not null references tenants(id),
    conversation_id uuid not null references conversations(id),
    run_id uuid,
    type text not null,
    data jsonb not null,
    created_at timestamptz not null default now()
);
comment on table live_events is '在线推送缓冲不写 WAL。重启后缓冲丢失时，从业务表恢复时间线。worker 每小时清理 1 小时前的记录。';
create index live_events_conversation on live_events (conversation_id, id);
create index live_events_created_at on live_events (created_at);

alter table runs add column merged_after_seq integer, add column user_error text;
alter table pending_actions add column tool_call_id text, add column detail text;
create index pending_actions_run_created on pending_actions (run_id, created_at);
create index runs_merged_into on runs (merged_into) where merged_into is not null;
create index runs_timeline on runs (tenant_id, conversation_id, created_at, id) where merged_into is null;
create index messages_run_seq on messages (run_id, seq);
create index files_delivered_run on files (run_id) where delivered;

-- +goose Down
drop index files_delivered_run;
drop index messages_run_seq;
drop index runs_timeline;
drop index runs_merged_into;
drop index pending_actions_run_created;
alter table pending_actions drop column detail, drop column tool_call_id;
alter table runs drop column user_error, drop column merged_after_seq;
drop table live_events;
create table events (
    id bigserial primary key,
    tenant_id uuid not null references tenants(id),
    conversation_id uuid not null references conversations(id),
    run_id uuid,
    type text not null,
    data jsonb not null,
    created_at timestamptz not null default now()
);
create index events_conversation on events (conversation_id, id);
