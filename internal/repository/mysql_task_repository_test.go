package repository

import (
	"context"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	mysqlDriver "github.com/go-sql-driver/mysql"

	"gonotify/internal/domain"
)

func TestMySQLTaskRepositoryCreatePersistsTaskOutboxAndDeliveryAtomically(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New() error = %v", err)
	}
	defer db.Close()
	repo := NewMySQLTaskRepository(db)
	now := time.Date(2026, 5, 14, 13, 30, 0, 0, time.UTC)
	task := domain.WebhookTask{ID: "task-1", AppID: "app-default", TargetURL: "https://example.com/callback", Payload: map[string]any{"order_id": "1001"}, Status: domain.StatusPending, MaxRetries: 3, RetryCount: 0, CreatedAt: now, UpdatedAt: now}
	outbox := domain.OutboxEvent{ID: "outbox-1", AppID: "app-default", TaskID: "task-1", Topic: domain.OutboxTopicWebhookDispatch, Status: domain.OutboxStatusPending, CreatedAt: now, UpdatedAt: now}
	delivery := domain.Delivery{ID: "delivery-1", AppID: "app-default", TaskID: "task-1", OutboxID: "outbox-1", ChannelType: domain.ChannelTypeWebhook, State: domain.DeliveryStatePending, IdempotencyKey: "task-1", AttemptCount: 0, MaxAttempts: 4, NextAttemptAt: now, CreatedAt: now, UpdatedAt: now}
	mock.ExpectBegin()
	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO webhook_tasks")).WithArgs(task.ID, task.AppID, task.TargetURL, nil, `{"order_id":"1001"}`, task.Status, task.MaxRetries, task.RetryCount, "", task.CreatedAt, task.UpdatedAt).WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO outbox_events")).WithArgs(outbox.ID, outbox.AppID, outbox.TaskID, outbox.Topic, outbox.Status, "", outbox.CreatedAt, outbox.UpdatedAt, nil, nil).WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO webhook_deliveries")).WithArgs(delivery.ID, delivery.AppID, delivery.TaskID, delivery.OutboxID, delivery.ChannelType, delivery.State, delivery.IdempotencyKey, delivery.AttemptCount, delivery.MaxAttempts, 0, "", "", "", delivery.NextAttemptAt, nil, nil, nil, nil, delivery.CreatedAt, delivery.UpdatedAt).WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()
	if err := repo.Create(context.Background(), task, outbox, delivery); err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations not met: %v", err)
	}
}

func TestMySQLTaskRepositoryCreateIdempotentReturnsExistingDedupeTask(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New() error = %v", err)
	}
	defer db.Close()
	repo := NewMySQLTaskRepository(db)
	now := time.Date(2026, 5, 16, 8, 10, 0, 0, time.UTC)
	task := domain.WebhookTask{ID: "task-new", AppID: "app-default", TargetURL: "https://example.com/callback", DedupeKey: "order-1001", Payload: map[string]any{"order_id": "1001"}, Status: domain.StatusPending, MaxRetries: 3, RetryCount: 0, CreatedAt: now, UpdatedAt: now}
	outbox := domain.OutboxEvent{ID: "outbox-new", AppID: "app-default", TaskID: task.ID, Topic: domain.OutboxTopicWebhookDispatch, Status: domain.OutboxStatusPending, CreatedAt: now, UpdatedAt: now}
	delivery := domain.Delivery{ID: "delivery-new", AppID: "app-default", TaskID: task.ID, OutboxID: outbox.ID, ChannelType: domain.ChannelTypeWebhook, State: domain.DeliveryStatePending, IdempotencyKey: "app-default:order-1001", MaxAttempts: 4, NextAttemptAt: now, CreatedAt: now, UpdatedAt: now}
	mock.ExpectBegin()
	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO webhook_tasks")).
		WithArgs(task.ID, task.AppID, task.TargetURL, task.DedupeKey, `{"order_id":"1001"}`, task.Status, task.MaxRetries, task.RetryCount, "", task.CreatedAt, task.UpdatedAt).
		WillReturnError(&mysqlDriver.MySQLError{Number: 1062, Message: "duplicate entry"})
	mock.ExpectRollback()
	mock.ExpectQuery(regexp.QuoteMeta("SELECT id, app_id, target_url, dedupe_key, payload, status, max_retries, retry_count, last_error, created_at, updated_at FROM webhook_tasks WHERE app_id = ? AND dedupe_key = ?")).
		WithArgs(task.AppID, task.DedupeKey).
		WillReturnRows(sqlmock.NewRows([]string{"id", "app_id", "target_url", "dedupe_key", "payload", "status", "max_retries", "retry_count", "last_error", "created_at", "updated_at"}).
			AddRow("task-existing", "app-default", "https://example.com/callback", "order-1001", `{"order_id":"1001"}`, domain.StatusPending, 3, 0, "", now, now))
	existing, duplicate, err := repo.CreateIdempotent(context.Background(), task, outbox, delivery)
	if err != nil {
		t.Fatalf("CreateIdempotent() error = %v", err)
	}
	if !duplicate || existing.ID != "task-existing" {
		t.Fatalf("expected existing duplicate task, duplicate=%t task=%#v", duplicate, existing)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations not met: %v", err)
	}
}

func TestMySQLTaskRepositoryClaimDeliveriesCreatesAttemptAndMarksProcessing(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New() error = %v", err)
	}
	defer db.Close()
	repo := NewMySQLTaskRepository(db)
	now := time.Date(2026, 5, 14, 13, 31, 0, 0, time.UTC)
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta("SELECT\n\t\td.id, d.app_id, d.task_id, d.outbox_id, d.channel_type, d.state, d.idempotency_key, d.attempt_count, d.max_attempts, d.last_http_status, d.last_error, d.last_failure_class, d.claimed_by, d.next_attempt_at, d.claimed_at, d.last_attempt_at, d.succeeded_at, d.dead_lettered_at, d.created_at, d.updated_at,\n\t\toe.id, oe.app_id, oe.task_id, oe.topic, oe.status, oe.last_error, oe.created_at, oe.updated_at, oe.processing_started_at, oe.completed_at,\n\t\twt.id, wt.app_id, wt.target_url, wt.dedupe_key, wt.payload, wt.status, wt.max_retries, wt.retry_count, wt.last_error, wt.created_at, wt.updated_at\n\tFROM webhook_deliveries d\n\tJOIN outbox_events oe ON oe.id = d.outbox_id\n\tJOIN webhook_tasks wt ON wt.id = d.task_id\n\tJOIN apps a ON a.id = d.app_id\n\tWHERE d.state IN (?, ?) AND (d.state != ? OR d.next_attempt_at <= ?) AND a.status != ?\n\tORDER BY d.next_attempt_at ASC, d.created_at ASC\n\tLIMIT ? FOR UPDATE SKIP LOCKED")).WithArgs(domain.DeliveryStatePending, domain.DeliveryStateRetryWait, domain.DeliveryStateRetryWait, now, domain.AppStatusPaused, 1).WillReturnRows(sqlmock.NewRows([]string{"d.id", "d.app_id", "d.task_id", "d.outbox_id", "d.channel_type", "d.state", "d.idempotency_key", "d.attempt_count", "d.max_attempts", "d.last_http_status", "d.last_error", "d.last_failure_class", "d.claimed_by", "d.next_attempt_at", "d.claimed_at", "d.last_attempt_at", "d.succeeded_at", "d.dead_lettered_at", "d.created_at", "d.updated_at", "oe.id", "oe.app_id", "oe.task_id", "oe.topic", "oe.status", "oe.last_error", "oe.created_at", "oe.updated_at", "oe.processing_started_at", "oe.completed_at", "wt.id", "wt.app_id", "wt.target_url", "wt.dedupe_key", "wt.payload", "wt.status", "wt.max_retries", "wt.retry_count", "wt.last_error", "wt.created_at", "wt.updated_at"}).AddRow("delivery-1", "app-default", "task-1", "outbox-1", domain.ChannelTypeWebhook, domain.DeliveryStatePending, "task-1", 0, 4, 0, "", "", "", now, nil, nil, nil, nil, now, now, "outbox-1", "app-default", "task-1", domain.OutboxTopicWebhookDispatch, domain.OutboxStatusPending, "", now, now, nil, nil, "task-1", "app-default", "https://example.com/callback", nil, `{"order_id":"1001"}`, domain.StatusPending, 3, 0, "", now, now))
	mock.ExpectExec(regexp.QuoteMeta("UPDATE webhook_deliveries SET state = ?, attempt_count = ?, claimed_by = ?, claimed_at = ?, last_attempt_at = ?, updated_at = ?, last_error = '', last_failure_class = '' WHERE id = ?")).WithArgs(domain.DeliveryStateProcessing, 1, "worker-1", now, now, now, "delivery-1").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(regexp.QuoteMeta("UPDATE webhook_tasks SET status = ?, updated_at = ?, last_error = '' WHERE id = ?")).WithArgs(domain.StatusProcessing, now, "task-1").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(regexp.QuoteMeta("UPDATE outbox_events SET status = ?, updated_at = ?, processing_started_at = ?, last_error = '' WHERE id = ?")).WithArgs(domain.OutboxStatusProcessing, now, now, "outbox-1").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO webhook_delivery_attempts (delivery_id, task_id, attempt_number, state, failure_class, idempotency_key, http_status, error_message, started_at, finished_at, created_at, updated_at) VALUES (?, ?, ?, ?, '', ?, 0, '', ?, NULL, ?, ?)")).WithArgs("delivery-1", "task-1", 1, domain.AttemptStateProcessing, "task-1", now, now, now).WillReturnResult(sqlmock.NewResult(41, 1))
	mock.ExpectCommit()
	jobs, err := repo.ClaimDeliveries(context.Background(), "worker-1", 1, now)
	if err != nil {
		t.Fatalf("ClaimDeliveries() error = %v", err)
	}
	if len(jobs) != 1 || jobs[0].Attempt.ID != 41 || jobs[0].Delivery.AttemptCount != 1 {
		t.Fatalf("unexpected jobs %#v", jobs)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations not met: %v", err)
	}
}

func TestMySQLTaskRepositoryRecoverStaleDeliveriesClosesAttempt(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New() error = %v", err)
	}
	defer db.Close()
	repo := NewMySQLTaskRepository(db)
	staleBefore := time.Date(2026, 5, 15, 11, 0, 0, 0, time.UTC)
	now := staleBefore.Add(time.Minute)
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta("SELECT id, task_id, outbox_id, attempt_count FROM webhook_deliveries WHERE state = ? AND claimed_at IS NOT NULL AND claimed_at <= ? FOR UPDATE")).
		WithArgs(domain.DeliveryStateProcessing, staleBefore).
		WillReturnRows(sqlmock.NewRows([]string{"id", "task_id", "outbox_id", "attempt_count"}).AddRow("delivery-1", "task-1", "outbox-1", 2))
	mock.ExpectExec(regexp.QuoteMeta("UPDATE webhook_delivery_attempts SET state = ?, failure_class = ?, error_message = ?, finished_at = ?, updated_at = ? WHERE delivery_id = ? AND attempt_number = ? AND state = ?")).
		WithArgs(domain.AttemptStateRecovered, domain.FailureClassRecovered, "recovered after stale claim timeout", now, now, "delivery-1", 2, domain.AttemptStateProcessing).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(regexp.QuoteMeta("UPDATE webhook_tasks SET status = ?, last_error = ?, updated_at = ? WHERE id = ?")).
		WithArgs(domain.StatusPending, domain.FailureClassRecovered, now, "task-1").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(regexp.QuoteMeta("UPDATE outbox_events SET status = ?, last_error = ?, processing_started_at = NULL, updated_at = ? WHERE id = ?")).
		WithArgs(domain.OutboxStatusPending, domain.FailureClassRecovered, now, "outbox-1").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(regexp.QuoteMeta("UPDATE webhook_deliveries SET state = ?, claimed_by = '', claimed_at = NULL, updated_at = ?, last_error = '', last_failure_class = '' WHERE state = ? AND claimed_at IS NOT NULL AND claimed_at <= ?")).
		WithArgs(domain.DeliveryStatePending, now, domain.DeliveryStateProcessing, staleBefore).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(regexp.QuoteMeta("UPDATE webhook_deliveries SET state = ?, updated_at = ? WHERE state = ? AND next_attempt_at <= ?")).
		WithArgs(domain.DeliveryStatePending, now, domain.DeliveryStateRetryWait, now).
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectCommit()
	count, err := repo.RecoverStaleDeliveries(context.Background(), staleBefore, now)
	if err != nil {
		t.Fatalf("RecoverStaleDeliveries() error = %v", err)
	}
	if count != 1 {
		t.Fatalf("expected 1 recovered delivery, got %d", count)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations not met: %v", err)
	}
}

func TestMySQLTaskRepositoryReplayResetsCounters(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New() error = %v", err)
	}
	defer db.Close()
	repo := NewMySQLTaskRepository(db)
	now := time.Date(2026, 5, 15, 12, 0, 0, 0, time.UTC)
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta("SELECT id, app_id, task_id, outbox_id, channel_type, state, idempotency_key, attempt_count, max_attempts, last_http_status, last_error, last_failure_class, claimed_by, next_attempt_at, claimed_at, last_attempt_at, succeeded_at, dead_lettered_at, created_at, updated_at FROM webhook_deliveries WHERE id = ? FOR UPDATE")).
		WithArgs("delivery-1").
		WillReturnRows(sqlmock.NewRows([]string{"id", "app_id", "task_id", "outbox_id", "channel_type", "state", "idempotency_key", "attempt_count", "max_attempts", "last_http_status", "last_error", "last_failure_class", "claimed_by", "next_attempt_at", "claimed_at", "last_attempt_at", "succeeded_at", "dead_lettered_at", "created_at", "updated_at"}).
			AddRow("delivery-1", "app-default", "task-1", "outbox-1", domain.ChannelTypeWebhook, domain.DeliveryStateDeadLetter, "task-1", 3, 4, 500, "boom", domain.FailureClassTerminal, "", now, nil, nil, nil, now, now, now))
	mock.ExpectExec(regexp.QuoteMeta("UPDATE webhook_deliveries SET state = ?, next_attempt_at = ?, claimed_by = '', claimed_at = NULL, dead_lettered_at = NULL, last_error = '', last_failure_class = '', attempt_count = CASE WHEN ? THEN 0 ELSE attempt_count END, updated_at = ? WHERE id = ?")).
		WithArgs(domain.DeliveryStatePending, now, true, now, "delivery-1").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(regexp.QuoteMeta("UPDATE webhook_tasks SET status = ?, last_error = '', retry_count = CASE WHEN ? THEN 0 ELSE retry_count END, updated_at = ? WHERE id = ?")).
		WithArgs(domain.StatusPending, true, now, "task-1").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(regexp.QuoteMeta("UPDATE outbox_events SET status = ?, last_error = '', processing_started_at = NULL, updated_at = ? WHERE id = ?")).
		WithArgs(domain.OutboxStatusPending, now, "outbox-1").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	delivery, err := repo.ReplayDelivery(context.Background(), "delivery-1", now)
	if err != nil {
		t.Fatalf("ReplayDelivery() error = %v", err)
	}
	if delivery.AttemptCount != 0 {
		t.Fatalf("expected replay to reset attempt count, got %d", delivery.AttemptCount)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations not met: %v", err)
	}
}

func TestMySQLTaskRepositoryReplayDeadLettersReportsPerItemErrors(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New() error = %v", err)
	}
	defer db.Close()
	repo := NewMySQLTaskRepository(db)
	now := time.Date(2026, 5, 15, 12, 30, 0, 0, time.UTC)
	rows := sqlmock.NewRows([]string{"id", "app_id", "task_id", "outbox_id", "channel_type", "state", "idempotency_key", "attempt_count", "max_attempts", "last_http_status", "last_error", "last_failure_class", "claimed_by", "next_attempt_at", "claimed_at", "last_attempt_at", "succeeded_at", "dead_lettered_at", "created_at", "updated_at"}).
		AddRow("delivery-fail", "app-default", "task-fail", "outbox-fail", domain.ChannelTypeWebhook, domain.DeliveryStateDeadLetter, "task-fail", 3, 4, 500, "boom", domain.FailureClassTerminal, "", now, nil, nil, nil, now, now, now).
		AddRow("delivery-ok", "app-default", "task-ok", "outbox-ok", domain.ChannelTypeWebhook, domain.DeliveryStateDeadLetter, "task-ok", 3, 4, 500, "boom", domain.FailureClassTerminal, "", now, nil, nil, nil, now, now, now)
	mock.ExpectQuery(regexp.QuoteMeta("SELECT id, app_id, task_id, outbox_id, channel_type, state, idempotency_key, attempt_count, max_attempts, last_http_status, last_error, last_failure_class, claimed_by, next_attempt_at, claimed_at, last_attempt_at, succeeded_at, dead_lettered_at, created_at, updated_at FROM webhook_deliveries WHERE state = ? AND app_id = ? ORDER BY updated_at ASC LIMIT ?")).
		WithArgs(domain.DeliveryStateDeadLetter, domain.DefaultAppID, 2).
		WillReturnRows(rows)
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta("SELECT id, app_id, task_id, outbox_id, channel_type, state, idempotency_key, attempt_count, max_attempts, last_http_status, last_error, last_failure_class, claimed_by, next_attempt_at, claimed_at, last_attempt_at, succeeded_at, dead_lettered_at, created_at, updated_at FROM webhook_deliveries WHERE id = ? FOR UPDATE")).
		WithArgs("delivery-fail").
		WillReturnRows(sqlmock.NewRows([]string{"id", "app_id", "task_id", "outbox_id", "channel_type", "state", "idempotency_key", "attempt_count", "max_attempts", "last_http_status", "last_error", "last_failure_class", "claimed_by", "next_attempt_at", "claimed_at", "last_attempt_at", "succeeded_at", "dead_lettered_at", "created_at", "updated_at"}).
			AddRow("delivery-fail", "app-default", "task-fail", "outbox-fail", domain.ChannelTypeWebhook, domain.DeliveryStateDeadLetter, "task-fail", 3, 4, 500, "boom", domain.FailureClassTerminal, "", now, nil, nil, nil, now, now, now))
	mock.ExpectExec(regexp.QuoteMeta("UPDATE webhook_deliveries SET state = ?, next_attempt_at = ?, claimed_by = '', claimed_at = NULL, dead_lettered_at = NULL, last_error = '', last_failure_class = '', attempt_count = CASE WHEN ? THEN 0 ELSE attempt_count END, updated_at = ? WHERE id = ?")).
		WithArgs(domain.DeliveryStatePending, now, true, now, "delivery-fail").
		WillReturnError(context.Canceled)
	mock.ExpectRollback()
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta("SELECT id, app_id, task_id, outbox_id, channel_type, state, idempotency_key, attempt_count, max_attempts, last_http_status, last_error, last_failure_class, claimed_by, next_attempt_at, claimed_at, last_attempt_at, succeeded_at, dead_lettered_at, created_at, updated_at FROM webhook_deliveries WHERE id = ? FOR UPDATE")).
		WithArgs("delivery-ok").
		WillReturnRows(sqlmock.NewRows([]string{"id", "app_id", "task_id", "outbox_id", "channel_type", "state", "idempotency_key", "attempt_count", "max_attempts", "last_http_status", "last_error", "last_failure_class", "claimed_by", "next_attempt_at", "claimed_at", "last_attempt_at", "succeeded_at", "dead_lettered_at", "created_at", "updated_at"}).
			AddRow("delivery-ok", "app-default", "task-ok", "outbox-ok", domain.ChannelTypeWebhook, domain.DeliveryStateDeadLetter, "task-ok", 3, 4, 500, "boom", domain.FailureClassTerminal, "", now, nil, nil, nil, now, now, now))
	mock.ExpectExec(regexp.QuoteMeta("UPDATE webhook_deliveries SET state = ?, next_attempt_at = ?, claimed_by = '', claimed_at = NULL, dead_lettered_at = NULL, last_error = '', last_failure_class = '', attempt_count = CASE WHEN ? THEN 0 ELSE attempt_count END, updated_at = ? WHERE id = ?")).
		WithArgs(domain.DeliveryStatePending, now, true, now, "delivery-ok").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(regexp.QuoteMeta("UPDATE webhook_tasks SET status = ?, last_error = '', retry_count = CASE WHEN ? THEN 0 ELSE retry_count END, updated_at = ? WHERE id = ?")).
		WithArgs(domain.StatusPending, true, now, "task-ok").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(regexp.QuoteMeta("UPDATE outbox_events SET status = ?, last_error = '', processing_started_at = NULL, updated_at = ? WHERE id = ?")).
		WithArgs(domain.OutboxStatusPending, now, "outbox-ok").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	result, err := repo.ReplayDeadLetters(context.Background(), domain.ReplayDeadLettersInput{AppID: domain.DefaultAppID, Limit: 2, RequestedAt: now})
	if err != nil {
		t.Fatalf("ReplayDeadLetters() error = %v", err)
	}
	if result.Replayed != 1 || result.Failed != 1 || len(result.Items) != 2 {
		t.Fatalf("expected one replayed and one failed item, got %#v", result)
	}
	if result.Items[0].DeliveryID != "delivery-fail" || result.Items[0].Status != domain.ReplayItemFailed || result.Items[0].Error == "" {
		t.Fatalf("expected failed item with reason, got %#v", result.Items[0])
	}
	if result.Items[1].DeliveryID != "delivery-ok" || result.Items[1].Status != domain.ReplayItemReplayed {
		t.Fatalf("expected replayed item, got %#v", result.Items[1])
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations not met: %v", err)
	}
}

func TestMySQLTaskRepositoryAppAndKeyLifecycle(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New() error = %v", err)
	}
	defer db.Close()
	repo := NewMySQLTaskRepository(db)
	now := time.Date(2026, 5, 16, 10, 0, 0, 0, time.UTC)
	app := domain.App{ID: "app-sql", Name: "SQL App", Status: domain.AppStatusActive, CreatedAt: now, UpdatedAt: now}
	key := domain.AppKey{ID: "key-sql", AppID: app.ID, Name: "primary", TokenHash: "hash-sql", TokenPrefix: "gnk_sql", Status: domain.AppKeyStatusActive, CreatedAt: now, UpdatedAt: now}

	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO apps (id, name, status, disabled_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)")).
		WithArgs(app.ID, app.Name, app.Status, nil, app.CreatedAt, app.UpdatedAt).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO app_keys (id, app_id, name, token_hash, token_prefix, status, last_used_at, disabled_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)")).
		WithArgs(key.ID, key.AppID, key.Name, key.TokenHash, key.TokenPrefix, key.Status, nil, nil, key.CreatedAt, key.UpdatedAt).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT id, app_id, name, token_hash, token_prefix, status, last_used_at, disabled_at, created_at, updated_at FROM app_keys WHERE token_hash = ?")).
		WithArgs(key.TokenHash).
		WillReturnRows(sqlmock.NewRows([]string{"id", "app_id", "name", "token_hash", "token_prefix", "status", "last_used_at", "disabled_at", "created_at", "updated_at"}).
			AddRow(key.ID, key.AppID, key.Name, key.TokenHash, key.TokenPrefix, key.Status, nil, nil, key.CreatedAt, key.UpdatedAt))
	disabledAt := now.Add(time.Minute)
	mock.ExpectExec(regexp.QuoteMeta("UPDATE app_keys SET status = ?, disabled_at = ?, updated_at = ? WHERE id = ?")).
		WithArgs(domain.AppKeyStatusDisabled, disabledAt, disabledAt, key.ID).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT id, app_id, name, token_hash, token_prefix, status, last_used_at, disabled_at, created_at, updated_at FROM app_keys WHERE id = ?")).
		WithArgs(key.ID).
		WillReturnRows(sqlmock.NewRows([]string{"id", "app_id", "name", "token_hash", "token_prefix", "status", "last_used_at", "disabled_at", "created_at", "updated_at"}).
			AddRow(key.ID, key.AppID, key.Name, key.TokenHash, key.TokenPrefix, domain.AppKeyStatusDisabled, nil, disabledAt, key.CreatedAt, disabledAt))

	if err := repo.CreateApp(context.Background(), app); err != nil {
		t.Fatalf("CreateApp() error = %v", err)
	}
	if err := repo.CreateAppKey(context.Background(), key); err != nil {
		t.Fatalf("CreateAppKey() error = %v", err)
	}
	loaded, err := repo.GetAppKeyByHash(context.Background(), key.TokenHash)
	if err != nil {
		t.Fatalf("GetAppKeyByHash() error = %v", err)
	}
	if loaded.ID != key.ID || loaded.TokenHash != key.TokenHash {
		t.Fatalf("unexpected loaded key %#v", loaded)
	}
	disabled, err := repo.DisableAppKey(context.Background(), key.ID, disabledAt)
	if err != nil {
		t.Fatalf("DisableAppKey() error = %v", err)
	}
	if disabled.Status != domain.AppKeyStatusDisabled || disabled.DisabledAt == nil {
		t.Fatalf("expected disabled key, got %#v", disabled)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations not met: %v", err)
	}
}
