CREATE TABLE IF NOT EXISTS audit_logs (
  id VARCHAR(64) PRIMARY KEY,
  actor VARCHAR(128) NOT NULL,
  action VARCHAR(128) NOT NULL,
  resource_type VARCHAR(64) NOT NULL,
  resource_id VARCHAR(128) NOT NULL,
  app_id VARCHAR(64) NULL,
  details JSON NOT NULL,
  created_at DATETIME(6) NOT NULL,
  KEY idx_audit_logs_created_at (created_at),
  KEY idx_audit_logs_app_created_at (app_id, created_at),
  KEY idx_audit_logs_action_created_at (action, created_at)
);
