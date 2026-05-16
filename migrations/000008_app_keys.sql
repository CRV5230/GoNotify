CREATE TABLE IF NOT EXISTS app_keys (
  id VARCHAR(64) PRIMARY KEY,
  app_id VARCHAR(64) NOT NULL,
  name VARCHAR(255) NOT NULL,
  token_hash CHAR(64) NOT NULL,
  token_prefix VARCHAR(24) NOT NULL,
  status VARCHAR(32) NOT NULL,
  last_used_at DATETIME(6) NULL,
  disabled_at DATETIME(6) NULL,
  created_at DATETIME(6) NOT NULL,
  updated_at DATETIME(6) NOT NULL,
  UNIQUE KEY uq_app_keys_token_hash (token_hash),
  KEY idx_app_keys_app_status_created (app_id, status, created_at),
  CONSTRAINT fk_app_keys_app FOREIGN KEY (app_id) REFERENCES apps(id)
);
