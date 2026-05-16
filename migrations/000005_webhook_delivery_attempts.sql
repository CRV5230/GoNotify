CREATE TABLE IF NOT EXISTS webhook_delivery_attempts (
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  delivery_id VARCHAR(64) NOT NULL,
  task_id VARCHAR(64) NOT NULL,
  attempt_number INT NOT NULL,
  state VARCHAR(32) NOT NULL,
  failure_class VARCHAR(64) NOT NULL,
  idempotency_key VARCHAR(128) NOT NULL,
  http_status INT NOT NULL,
  error_message TEXT NOT NULL,
  started_at DATETIME(6) NOT NULL,
  finished_at DATETIME(6) NULL,
  created_at DATETIME(6) NOT NULL,
  updated_at DATETIME(6) NOT NULL,
  UNIQUE KEY uq_delivery_attempt (delivery_id, attempt_number),
  KEY idx_attempts_delivery_started (delivery_id, started_at),
  CONSTRAINT fk_attempts_delivery FOREIGN KEY (delivery_id) REFERENCES webhook_deliveries(id),
  CONSTRAINT fk_attempts_task FOREIGN KEY (task_id) REFERENCES webhook_tasks(id)
);
