CREATE TABLE IF NOT EXISTS webhook_tasks (
  id VARCHAR(64) PRIMARY KEY,
  app_id VARCHAR(64) NOT NULL,
  target_url TEXT NOT NULL,
  payload JSON NOT NULL,
  status VARCHAR(32) NOT NULL,
  max_retries INT NOT NULL,
  retry_count INT NOT NULL,
  last_error TEXT NOT NULL,
  created_at DATETIME(6) NOT NULL,
  updated_at DATETIME(6) NOT NULL,
  KEY idx_webhook_tasks_app_created_at (app_id, created_at),
  CONSTRAINT fk_webhook_tasks_app FOREIGN KEY (app_id) REFERENCES apps(id)
);
