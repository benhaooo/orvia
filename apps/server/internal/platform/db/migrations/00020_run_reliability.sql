-- +goose Up
create unique index runs_one_running_per_conversation on runs (tenant_id, conversation_id) where status = 'running';

-- +goose Down
drop index runs_one_running_per_conversation;
