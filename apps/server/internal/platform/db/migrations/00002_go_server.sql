-- The Go server drops Redis: scheduled tasks carry their next run time (the scheduler polls it), and the Feishu
-- long connection's health lives in a table any process can read.

-- +goose Up
ALTER TABLE scheduled_tasks ADD COLUMN IF NOT EXISTS next_run_at timestamptz;
CREATE INDEX IF NOT EXISTS scheduled_tasks_due ON scheduled_tasks (next_run_at) WHERE enabled AND deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS integration_status (
  platform text NOT NULL,
  app_id text NOT NULL,
  -- idle | connecting | connected | reconnecting | failed
  state text NOT NULL,
  error text,
  -- Refreshed every 30 s while a gateway holds the connection; older than 90 s means nobody is connected.
  updated_at timestamptz NOT NULL DEFAULT now(),
  last_event_at timestamptz,
  PRIMARY KEY (platform, app_id)
);

-- +goose Down
DROP TABLE IF EXISTS integration_status;
DROP INDEX IF EXISTS scheduled_tasks_due;
ALTER TABLE scheduled_tasks DROP COLUMN IF EXISTS next_run_at;
