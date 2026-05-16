ALTER TABLE webhook_tasks
  ADD COLUMN dedupe_key VARCHAR(191) NULL AFTER target_url,
  ADD UNIQUE KEY uq_webhook_tasks_app_dedupe (app_id, dedupe_key);
