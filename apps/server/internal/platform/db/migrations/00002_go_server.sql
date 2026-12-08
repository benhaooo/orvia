-- Go 服务端不再依赖 Redis：定时任务直接记录下次运行时间供调度器轮询，飞书长连接的健康状态也存入数据库表，方便任意进程读取。

-- +goose Up
ALTER TABLE scheduled_tasks ADD COLUMN IF NOT EXISTS next_run_at timestamptz;
CREATE INDEX IF NOT EXISTS scheduled_tasks_due ON scheduled_tasks (next_run_at) WHERE enabled AND deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS integration_status (
  platform text NOT NULL,
  app_id text NOT NULL,
  -- 状态取值：idle | connecting | connected | reconnecting | failed
  state text NOT NULL,
  error text,
  -- 网关持有连接期间每 30 秒刷新一次；超过 90 秒未更新即视为无连接。
  updated_at timestamptz NOT NULL DEFAULT now(),
  last_event_at timestamptz,
  PRIMARY KEY (platform, app_id)
);

-- +goose Down
DROP TABLE IF EXISTS integration_status;
DROP INDEX IF EXISTS scheduled_tasks_due;
ALTER TABLE scheduled_tasks DROP COLUMN IF EXISTS next_run_at;
