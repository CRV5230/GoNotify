CREATE TABLE IF NOT EXISTS outbox_events (
  id VARCHAR(64) PRIMARY KEY,
  app_id VARCHAR(64) NOT NULL,
  task_id VARCHAR(64) NOT NULL,
  topic VARCHAR(128) NOT NULL,
  status VARCHAR(32) NOT NULL,
  last_error TEXT NOT NULL,
  created_at DATETIME(6) NOT NULL,
  updated_at DATETIME(6) NOT NULL,
  processing_started_at DATETIME(6) NULL,
  completed_at DATETIME(6) NULL,
  KEY idx_outbox_events_status_created_at (status, created_at),
  KEY idx_outbox_events_task_id (task_id),
  CONSTRAINT fk_outbox_events_app FOREIGN KEY (app_id) REFERENCES apps(id),
  CONSTRAINT fk_outbox_events_task FOREIGN KEY (task_id) REFERENCES webhook_tasks(id)
);
