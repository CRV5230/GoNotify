package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	mysqlDriver "github.com/go-sql-driver/mysql"

	"gonotify/internal/domain"
)

type MySQLTaskRepository struct {
	db *sql.DB
}

func NewMySQLTaskRepository(db *sql.DB) *MySQLTaskRepository {
	return &MySQLTaskRepository{db: db}
}

func (r *MySQLTaskRepository) EnsureApp(ctx context.Context, app domain.App) error {
	if app.Status == "" {
		app.Status = domain.AppStatusActive
	}
	_, err := r.db.ExecContext(ctx, "INSERT INTO apps (id, name, status, disabled_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?) ON DUPLICATE KEY UPDATE name = VALUES(name), status = VALUES(status), disabled_at = VALUES(disabled_at), updated_at = VALUES(updated_at)", app.ID, app.Name, app.Status, app.DisabledAt, app.CreatedAt, app.UpdatedAt)
	return err
}

func (r *MySQLTaskRepository) CreateApp(ctx context.Context, app domain.App) error {
	if app.Status == "" {
		app.Status = domain.AppStatusActive
	}
	_, err := r.db.ExecContext(ctx, "INSERT INTO apps (id, name, status, disabled_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)", app.ID, app.Name, app.Status, app.DisabledAt, app.CreatedAt, app.UpdatedAt)
	return err
}

func (r *MySQLTaskRepository) GetApp(ctx context.Context, id string) (domain.App, error) {
	row := r.db.QueryRowContext(ctx, "SELECT id, name, status, disabled_at, created_at, updated_at FROM apps WHERE id = ?", id)
	return scanApp(row)
}

func (r *MySQLTaskRepository) ListApps(ctx context.Context, limit int) ([]domain.App, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	rows, err := r.db.QueryContext(ctx, "SELECT id, name, status, disabled_at, created_at, updated_at FROM apps ORDER BY created_at DESC LIMIT ?", limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	apps := make([]domain.App, 0)
	for rows.Next() {
		app, err := scanApp(rows)
		if err != nil {
			return nil, err
		}
		apps = append(apps, app)
	}
	return apps, rows.Err()
}

func (r *MySQLTaskRepository) SetAppStatus(ctx context.Context, id, status string, updatedAt time.Time) (domain.App, error) {
	var disabledAt any
	if status == domain.AppStatusDisabled {
		disabledAt = updatedAt
	}
	result, err := r.db.ExecContext(ctx, "UPDATE apps SET status = ?, disabled_at = ?, updated_at = ? WHERE id = ?", status, disabledAt, updatedAt, id)
	if err != nil {
		return domain.App{}, err
	}
	if rows, _ := result.RowsAffected(); rows == 0 {
		return domain.App{}, ErrAppNotFound
	}
	return r.GetApp(ctx, id)
}

func (r *MySQLTaskRepository) CreateAppKey(ctx context.Context, key domain.AppKey) error {
	if key.Status == "" {
		key.Status = domain.AppKeyStatusActive
	}
	_, err := r.db.ExecContext(ctx, "INSERT INTO app_keys (id, app_id, name, token_hash, token_prefix, status, last_used_at, disabled_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)", key.ID, key.AppID, key.Name, key.TokenHash, key.TokenPrefix, key.Status, key.LastUsedAt, key.DisabledAt, key.CreatedAt, key.UpdatedAt)
	return err
}

func (r *MySQLTaskRepository) RotateAppKey(ctx context.Context, key domain.AppKey, rotatedAt time.Time) error {
	if key.Status == "" {
		key.Status = domain.AppKeyStatusActive
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx)
	if _, err := tx.ExecContext(ctx, "INSERT INTO app_keys (id, app_id, name, token_hash, token_prefix, status, last_used_at, disabled_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)", key.ID, key.AppID, key.Name, key.TokenHash, key.TokenPrefix, key.Status, key.LastUsedAt, key.DisabledAt, key.CreatedAt, key.UpdatedAt); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE app_keys SET status = ?, disabled_at = ?, updated_at = ? WHERE app_id = ? AND id != ? AND status = ?", domain.AppKeyStatusDisabled, rotatedAt, rotatedAt, key.AppID, key.ID, domain.AppKeyStatusActive); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *MySQLTaskRepository) GetAppKeyByHash(ctx context.Context, tokenHash string) (domain.AppKey, error) {
	row := r.db.QueryRowContext(ctx, "SELECT id, app_id, name, token_hash, token_prefix, status, last_used_at, disabled_at, created_at, updated_at FROM app_keys WHERE token_hash = ?", tokenHash)
	return scanAppKey(row)
}

func (r *MySQLTaskRepository) ListAppKeys(ctx context.Context, appID string) ([]domain.AppKey, error) {
	rows, err := r.db.QueryContext(ctx, "SELECT id, app_id, name, token_hash, token_prefix, status, last_used_at, disabled_at, created_at, updated_at FROM app_keys WHERE app_id = ? ORDER BY created_at DESC", appID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	keys := make([]domain.AppKey, 0)
	for rows.Next() {
		key, err := scanAppKey(rows)
		if err != nil {
			return nil, err
		}
		keys = append(keys, key)
	}
	return keys, rows.Err()
}

func (r *MySQLTaskRepository) DisableAppKey(ctx context.Context, id string, disabledAt time.Time) (domain.AppKey, error) {
	result, err := r.db.ExecContext(ctx, "UPDATE app_keys SET status = ?, disabled_at = ?, updated_at = ? WHERE id = ?", domain.AppKeyStatusDisabled, disabledAt, disabledAt, id)
	if err != nil {
		return domain.AppKey{}, err
	}
	if rows, _ := result.RowsAffected(); rows == 0 {
		return domain.AppKey{}, ErrAppKeyNotFound
	}
	row := r.db.QueryRowContext(ctx, "SELECT id, app_id, name, token_hash, token_prefix, status, last_used_at, disabled_at, created_at, updated_at FROM app_keys WHERE id = ?", id)
	return scanAppKey(row)
}

func (r *MySQLTaskRepository) DisableActiveAppKeys(ctx context.Context, appID string, disabledAt time.Time) (int, error) {
	result, err := r.db.ExecContext(ctx, "UPDATE app_keys SET status = ?, disabled_at = ?, updated_at = ? WHERE app_id = ? AND status = ?", domain.AppKeyStatusDisabled, disabledAt, disabledAt, appID, domain.AppKeyStatusActive)
	if err != nil {
		return 0, err
	}
	count, _ := result.RowsAffected()
	return int(count), nil
}

func (r *MySQLTaskRepository) TouchAppKey(ctx context.Context, id string, usedAt time.Time) error {
	_, err := r.db.ExecContext(ctx, "UPDATE app_keys SET last_used_at = ?, updated_at = ? WHERE id = ?", usedAt, usedAt, id)
	return err
}

func (r *MySQLTaskRepository) Create(ctx context.Context, task domain.WebhookTask, outbox domain.OutboxEvent, delivery domain.Delivery) error {
	_, _, err := r.CreateIdempotent(ctx, task, outbox, delivery)
	return err
}

func (r *MySQLTaskRepository) CreateIdempotent(ctx context.Context, task domain.WebhookTask, outbox domain.OutboxEvent, delivery domain.Delivery) (domain.WebhookTask, bool, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.WebhookTask{}, false, err
	}
	defer rollback(tx)

	payloadJSON, err := json.Marshal(task.Payload)
	if err != nil {
		return domain.WebhookTask{}, false, fmt.Errorf("marshal task payload: %w", err)
	}

	if _, err := tx.ExecContext(ctx, "INSERT INTO webhook_tasks (id, app_id, target_url, dedupe_key, payload, status, max_retries, retry_count, last_error, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)", task.ID, task.AppID, task.TargetURL, nullableString(task.DedupeKey), string(payloadJSON), task.Status, task.MaxRetries, task.RetryCount, task.LastError, task.CreatedAt, task.UpdatedAt); err != nil {
		if task.DedupeKey != "" && isDuplicateKeyError(err) {
			_ = tx.Rollback()
			existing, findErr := r.FindByDedupeKey(ctx, task.AppID, task.DedupeKey)
			return existing, findErr == nil, findErr
		}
		return domain.WebhookTask{}, false, err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO outbox_events (id, app_id, task_id, topic, status, last_error, created_at, updated_at, processing_started_at, completed_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)", outbox.ID, outbox.AppID, outbox.TaskID, outbox.Topic, outbox.Status, outbox.LastError, outbox.CreatedAt, outbox.UpdatedAt, outbox.ProcessingStartedAt, outbox.CompletedAt); err != nil {
		return domain.WebhookTask{}, false, err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO webhook_deliveries (id, app_id, task_id, outbox_id, channel_type, state, idempotency_key, attempt_count, max_attempts, last_http_status, last_error, last_failure_class, claimed_by, next_attempt_at, claimed_at, last_attempt_at, succeeded_at, dead_lettered_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)", delivery.ID, delivery.AppID, delivery.TaskID, delivery.OutboxID, delivery.ChannelType, delivery.State, delivery.IdempotencyKey, delivery.AttemptCount, delivery.MaxAttempts, delivery.LastHTTPStatus, delivery.LastError, delivery.LastFailureClass, delivery.ClaimedBy, delivery.NextAttemptAt, delivery.ClaimedAt, delivery.LastAttemptAt, delivery.SucceededAt, delivery.DeadLetteredAt, delivery.CreatedAt, delivery.UpdatedAt); err != nil {
		return domain.WebhookTask{}, false, err
	}
	return task, false, tx.Commit()
}

func (r *MySQLTaskRepository) GetByID(ctx context.Context, id string) (domain.WebhookTask, error) {
	row := r.db.QueryRowContext(ctx, "SELECT id, app_id, target_url, dedupe_key, payload, status, max_retries, retry_count, last_error, created_at, updated_at FROM webhook_tasks WHERE id = ?", id)
	return scanTask(row)
}

func (r *MySQLTaskRepository) FindByDedupeKey(ctx context.Context, appID, dedupeKey string) (domain.WebhookTask, error) {
	row := r.db.QueryRowContext(ctx, "SELECT id, app_id, target_url, dedupe_key, payload, status, max_retries, retry_count, last_error, created_at, updated_at FROM webhook_tasks WHERE app_id = ? AND dedupe_key = ?", appID, dedupeKey)
	return scanTask(row)
}

func (r *MySQLTaskRepository) ListByApp(ctx context.Context, filter domain.TaskFilter) ([]domain.WebhookTask, error) {
	if filter.Limit <= 0 {
		filter.Limit = 50
	}
	if filter.Limit > 200 {
		filter.Limit = 200
	}
	query := "SELECT id, app_id, target_url, dedupe_key, payload, status, max_retries, retry_count, last_error, created_at, updated_at FROM webhook_tasks"
	args := make([]any, 0, 2)
	if filter.AppID != "" {
		query += " WHERE app_id = ?"
		args = append(args, filter.AppID)
	}
	query += " ORDER BY created_at DESC LIMIT ?"
	args = append(args, filter.Limit)
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tasks := make([]domain.WebhookTask, 0)
	for rows.Next() {
		task, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		tasks = append(tasks, task)
	}
	return tasks, rows.Err()
}

func scanApp(scanner interface{ Scan(dest ...any) error }) (domain.App, error) {
	var app domain.App
	if err := scanner.Scan(&app.ID, &app.Name, &app.Status, &app.DisabledAt, &app.CreatedAt, &app.UpdatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.App{}, ErrAppNotFound
		}
		return domain.App{}, err
	}
	return app, nil
}

func scanAppKey(scanner interface{ Scan(dest ...any) error }) (domain.AppKey, error) {
	var key domain.AppKey
	if err := scanner.Scan(&key.ID, &key.AppID, &key.Name, &key.TokenHash, &key.TokenPrefix, &key.Status, &key.LastUsedAt, &key.DisabledAt, &key.CreatedAt, &key.UpdatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.AppKey{}, ErrAppKeyNotFound
		}
		return domain.AppKey{}, err
	}
	return key, nil
}

func scanTask(scanner interface{ Scan(dest ...any) error }) (domain.WebhookTask, error) {
	var task domain.WebhookTask
	var payloadJSON []byte
	var dedupeKey sql.NullString
	if err := scanner.Scan(&task.ID, &task.AppID, &task.TargetURL, &dedupeKey, &payloadJSON, &task.Status, &task.MaxRetries, &task.RetryCount, &task.LastError, &task.CreatedAt, &task.UpdatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.WebhookTask{}, ErrTaskNotFound
		}
		return domain.WebhookTask{}, err
	}
	payload, err := decodePayload(payloadJSON)
	if err != nil {
		return domain.WebhookTask{}, err
	}
	task.DedupeKey = dedupeKey.String
	task.Payload = payload
	return task, nil
}

func (r *MySQLTaskRepository) RecoverStaleDeliveries(ctx context.Context, staleBefore, now time.Time) (int, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer rollback(tx)
	rows, err := tx.QueryContext(ctx, "SELECT id, task_id, outbox_id, attempt_count FROM webhook_deliveries WHERE state = ? AND claimed_at IS NOT NULL AND claimed_at <= ? FOR UPDATE", domain.DeliveryStateProcessing, staleBefore)
	if err != nil {
		return 0, err
	}
	type staleDelivery struct {
		deliveryID   string
		taskID       string
		outboxID     string
		attemptCount int
	}
	var stale []staleDelivery
	for rows.Next() {
		var item staleDelivery
		if err := rows.Scan(&item.deliveryID, &item.taskID, &item.outboxID, &item.attemptCount); err != nil {
			_ = rows.Close()
			return 0, err
		}
		stale = append(stale, item)
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	for _, item := range stale {
		if _, err := tx.ExecContext(ctx, "UPDATE webhook_delivery_attempts SET state = ?, failure_class = ?, error_message = ?, finished_at = ?, updated_at = ? WHERE delivery_id = ? AND attempt_number = ? AND state = ?", domain.AttemptStateRecovered, domain.FailureClassRecovered, "recovered after stale claim timeout", now, now, item.deliveryID, item.attemptCount, domain.AttemptStateProcessing); err != nil {
			return 0, err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE webhook_tasks SET status = ?, last_error = ?, updated_at = ? WHERE id = ?", domain.StatusPending, domain.FailureClassRecovered, now, item.taskID); err != nil {
			return 0, err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE outbox_events SET status = ?, last_error = ?, processing_started_at = NULL, updated_at = ? WHERE id = ?", domain.OutboxStatusPending, domain.FailureClassRecovered, now, item.outboxID); err != nil {
			return 0, err
		}
	}
	result, err := tx.ExecContext(ctx, "UPDATE webhook_deliveries SET state = ?, claimed_by = '', claimed_at = NULL, updated_at = ?, last_error = '', last_failure_class = '' WHERE state = ? AND claimed_at IS NOT NULL AND claimed_at <= ?", domain.DeliveryStatePending, now, domain.DeliveryStateProcessing, staleBefore)
	if err != nil {
		return 0, err
	}
	count1, _ := result.RowsAffected()
	result, err = tx.ExecContext(ctx, "UPDATE webhook_deliveries SET state = ?, updated_at = ? WHERE state = ? AND next_attempt_at <= ?", domain.DeliveryStatePending, now, domain.DeliveryStateRetryWait, now)
	if err != nil {
		return int(count1), err
	}
	count2, _ := result.RowsAffected()
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return int(count1 + count2), nil
}

func (r *MySQLTaskRepository) ClaimDeliveries(ctx context.Context, workerID string, limit int, now time.Time) ([]domain.DeliveryJob, error) {
	if limit <= 0 {
		limit = 1
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer rollback(tx)

	rows, err := tx.QueryContext(ctx, `SELECT
		d.id, d.app_id, d.task_id, d.outbox_id, d.channel_type, d.state, d.idempotency_key, d.attempt_count, d.max_attempts, d.last_http_status, d.last_error, d.last_failure_class, d.claimed_by, d.next_attempt_at, d.claimed_at, d.last_attempt_at, d.succeeded_at, d.dead_lettered_at, d.created_at, d.updated_at,
		oe.id, oe.app_id, oe.task_id, oe.topic, oe.status, oe.last_error, oe.created_at, oe.updated_at, oe.processing_started_at, oe.completed_at,
		wt.id, wt.app_id, wt.target_url, wt.dedupe_key, wt.payload, wt.status, wt.max_retries, wt.retry_count, wt.last_error, wt.created_at, wt.updated_at
	FROM webhook_deliveries d
	JOIN outbox_events oe ON oe.id = d.outbox_id
	JOIN webhook_tasks wt ON wt.id = d.task_id
	JOIN apps a ON a.id = d.app_id
	WHERE d.state IN (?, ?) AND (d.state != ? OR d.next_attempt_at <= ?) AND a.status != ?
	ORDER BY d.next_attempt_at ASC, d.created_at ASC
	LIMIT ? FOR UPDATE SKIP LOCKED`, domain.DeliveryStatePending, domain.DeliveryStateRetryWait, domain.DeliveryStateRetryWait, now, domain.AppStatusPaused, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	jobs := make([]domain.DeliveryJob, 0, limit)
	for rows.Next() {
		job, err := scanDeliveryJoin(rows)
		if err != nil {
			return nil, err
		}
		jobs = append(jobs, job)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	for i := range jobs {
		job := &jobs[i]
		attemptNumber := job.Delivery.AttemptCount + 1
		if _, err := tx.ExecContext(ctx, "UPDATE webhook_deliveries SET state = ?, attempt_count = ?, claimed_by = ?, claimed_at = ?, last_attempt_at = ?, updated_at = ?, last_error = '', last_failure_class = '' WHERE id = ?", domain.DeliveryStateProcessing, attemptNumber, workerID, now, now, now, job.Delivery.ID); err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE webhook_tasks SET status = ?, updated_at = ?, last_error = '' WHERE id = ?", domain.StatusProcessing, now, job.Task.ID); err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE outbox_events SET status = ?, updated_at = ?, processing_started_at = ?, last_error = '' WHERE id = ?", domain.OutboxStatusProcessing, now, now, job.Outbox.ID); err != nil {
			return nil, err
		}
		result, err := tx.ExecContext(ctx, "INSERT INTO webhook_delivery_attempts (delivery_id, task_id, attempt_number, state, failure_class, idempotency_key, http_status, error_message, started_at, finished_at, created_at, updated_at) VALUES (?, ?, ?, ?, '', ?, 0, '', ?, NULL, ?, ?)", job.Delivery.ID, job.Task.ID, attemptNumber, domain.AttemptStateProcessing, job.Delivery.IdempotencyKey, now, now, now)
		if err != nil {
			return nil, err
		}
		attemptID, err := result.LastInsertId()
		if err != nil {
			return nil, err
		}
		job.Delivery.State = domain.DeliveryStateProcessing
		job.Delivery.AttemptCount = attemptNumber
		job.Delivery.ClaimedBy = workerID
		job.Delivery.ClaimedAt = ptrTime(now)
		job.Delivery.LastAttemptAt = ptrTime(now)
		job.Delivery.UpdatedAt = now
		job.Task.Status = domain.StatusProcessing
		job.Task.UpdatedAt = now
		job.Outbox.Status = domain.OutboxStatusProcessing
		job.Outbox.UpdatedAt = now
		job.Outbox.ProcessingStartedAt = ptrTime(now)
		job.Attempt = domain.DeliveryAttempt{ID: attemptID, DeliveryID: job.Delivery.ID, TaskID: job.Task.ID, AttemptNumber: attemptNumber, State: domain.AttemptStateProcessing, IdempotencyKey: job.Delivery.IdempotencyKey, StartedAt: now, CreatedAt: now, UpdatedAt: now}
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return jobs, nil
}

func (r *MySQLTaskRepository) CompleteDelivery(ctx context.Context, input domain.CompleteDeliveryInput) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx)

	result, err := tx.ExecContext(ctx, "UPDATE webhook_delivery_attempts SET state = ?, http_status = ?, error_message = '', failure_class = '', finished_at = ?, updated_at = ? WHERE id = ? AND delivery_id = ? AND state = ?", domain.AttemptStateSucceeded, input.HTTPStatus, input.CompletedAt, input.CompletedAt, input.AttemptID, input.DeliveryID, domain.AttemptStateProcessing)
	if err != nil {
		return err
	}
	if rows, _ := result.RowsAffected(); rows == 0 {
		return ErrDeliveryConflict
	}
	query := "UPDATE webhook_deliveries SET state = ?, last_http_status = ?, last_error = '', last_failure_class = '', claimed_by = '', claimed_at = NULL, succeeded_at = ?, updated_at = ? WHERE id = ? AND state = ?"
	args := []any{domain.DeliveryStateSucceeded, input.HTTPStatus, input.CompletedAt, input.CompletedAt, input.DeliveryID, domain.DeliveryStateProcessing}
	if input.ClaimedBy != "" {
		query += " AND claimed_by = ?"
		args = append(args, input.ClaimedBy)
	}
	result, err = tx.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	if rows, _ := result.RowsAffected(); rows == 0 {
		return ErrDeliveryConflict
	}
	if _, err := tx.ExecContext(ctx, "UPDATE webhook_tasks SET status = ?, retry_count = GREATEST(0, retry_count), last_error = '', updated_at = ? WHERE id = ?", domain.StatusSucceeded, input.CompletedAt, input.TaskID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE outbox_events SET status = ?, completed_at = ?, last_error = '', updated_at = ? WHERE id = ?", domain.OutboxStatusCompleted, input.CompletedAt, input.CompletedAt, input.OutboxID); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *MySQLTaskRepository) FailDelivery(ctx context.Context, input domain.FailDeliveryInput) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx)

	nextState := domain.DeliveryStateDeadLetter
	taskState := domain.StatusDeadLetter
	outboxState := domain.OutboxStatusFailed
	var deadLetteredAt any = input.FailedAt
	var nextAttemptAt any = nil
	if input.ShouldRetry {
		nextState = domain.DeliveryStateRetryWait
		taskState = domain.StatusPending
		outboxState = domain.OutboxStatusPending
		deadLetteredAt = nil
		nextAttemptAt = input.NextAttemptAt
	}
	result, err := tx.ExecContext(ctx, "UPDATE webhook_delivery_attempts SET state = ?, failure_class = ?, http_status = ?, error_message = ?, finished_at = ?, updated_at = ? WHERE id = ? AND delivery_id = ? AND state = ?", domain.AttemptStateFailed, input.FailureClass, input.HTTPStatus, input.ErrorMessage, input.FailedAt, input.FailedAt, input.AttemptID, input.DeliveryID, domain.AttemptStateProcessing)
	if err != nil {
		return err
	}
	if rows, _ := result.RowsAffected(); rows == 0 {
		return ErrDeliveryConflict
	}
	query := "UPDATE webhook_deliveries SET state = ?, last_http_status = ?, last_error = ?, last_failure_class = ?, claimed_by = '', claimed_at = NULL, next_attempt_at = COALESCE(?, next_attempt_at), dead_lettered_at = ?, updated_at = ? WHERE id = ? AND state = ?"
	args := []any{nextState, input.HTTPStatus, input.ErrorMessage, input.FailureClass, nextAttemptAt, deadLetteredAt, input.FailedAt, input.DeliveryID, domain.DeliveryStateProcessing}
	if input.ClaimedBy != "" {
		query += " AND claimed_by = ?"
		args = append(args, input.ClaimedBy)
	}
	result, err = tx.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	if rows, _ := result.RowsAffected(); rows == 0 {
		return ErrDeliveryConflict
	}
	if _, err := tx.ExecContext(ctx, "UPDATE webhook_tasks SET status = ?, retry_count = retry_count + 1, last_error = ?, updated_at = ? WHERE id = ?", taskState, input.ErrorMessage, input.FailedAt, input.TaskID); err != nil {
		return err
	}
	if input.ShouldRetry {
		if _, err := tx.ExecContext(ctx, "UPDATE outbox_events SET status = ?, last_error = ?, processing_started_at = NULL, updated_at = ? WHERE id = ?", outboxState, input.ErrorMessage, input.FailedAt, input.OutboxID); err != nil {
			return err
		}
	} else {
		if _, err := tx.ExecContext(ctx, "UPDATE outbox_events SET status = ?, last_error = ?, updated_at = ? WHERE id = ?", outboxState, input.ErrorMessage, input.FailedAt, input.OutboxID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (r *MySQLTaskRepository) ListDeliveries(ctx context.Context, filter domain.DeliveryFilter) ([]domain.DeliverySummary, error) {
	if filter.Limit <= 0 {
		filter.Limit = 50
	}
	if filter.Limit > 200 {
		filter.Limit = 200
	}
	query := `SELECT d.id, d.app_id, d.task_id, d.outbox_id, d.channel_type, d.state, d.idempotency_key, d.attempt_count, d.max_attempts, d.last_http_status, d.last_error, d.last_failure_class, d.claimed_by, d.next_attempt_at, d.claimed_at, d.last_attempt_at, d.succeeded_at, d.dead_lettered_at, d.created_at, d.updated_at, wt.target_url, wt.status FROM webhook_deliveries d JOIN webhook_tasks wt ON wt.id = d.task_id`
	args := make([]any, 0, 3)
	conds := make([]string, 0, 2)
	if filter.AppID != "" {
		conds = append(conds, "d.app_id = ?")
		args = append(args, filter.AppID)
	}
	if filter.State != "" {
		conds = append(conds, "d.state = ?")
		args = append(args, filter.State)
	}
	if filter.TaskID != "" {
		conds = append(conds, "d.task_id = ?")
		args = append(args, filter.TaskID)
	}
	if len(conds) > 0 {
		// #nosec G202 -- conditions are fixed literals selected by this function; all values stay parameterized.
		query += " WHERE " + strings.Join(conds, " AND ")
	}
	query += " ORDER BY d.created_at DESC LIMIT ?"
	args = append(args, filter.Limit)
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.DeliverySummary, 0)
	for rows.Next() {
		item, err := scanDeliverySummary(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r *MySQLTaskRepository) GetDelivery(ctx context.Context, id string) (domain.DeliveryDetail, error) {
	row := r.db.QueryRowContext(ctx, `SELECT
		d.id, d.app_id, d.task_id, d.outbox_id, d.channel_type, d.state, d.idempotency_key, d.attempt_count, d.max_attempts, d.last_http_status, d.last_error, d.last_failure_class, d.claimed_by, d.next_attempt_at, d.claimed_at, d.last_attempt_at, d.succeeded_at, d.dead_lettered_at, d.created_at, d.updated_at,
		oe.id, oe.app_id, oe.task_id, oe.topic, oe.status, oe.last_error, oe.created_at, oe.updated_at, oe.processing_started_at, oe.completed_at,
		wt.id, wt.app_id, wt.target_url, wt.dedupe_key, wt.payload, wt.status, wt.max_retries, wt.retry_count, wt.last_error, wt.created_at, wt.updated_at
	FROM webhook_deliveries d
	JOIN outbox_events oe ON oe.id = d.outbox_id
	JOIN webhook_tasks wt ON wt.id = d.task_id
	WHERE d.id = ?`, id)
	detail, err := scanDeliveryDetailRow(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.DeliveryDetail{}, ErrDeliveryNotFound
		}
		return domain.DeliveryDetail{}, err
	}
	attemptRows, err := r.db.QueryContext(ctx, "SELECT id, delivery_id, task_id, attempt_number, state, failure_class, idempotency_key, http_status, error_message, started_at, finished_at, created_at, updated_at FROM webhook_delivery_attempts WHERE delivery_id = ? ORDER BY attempt_number ASC", id)
	if err != nil {
		return domain.DeliveryDetail{}, err
	}
	defer attemptRows.Close()
	for attemptRows.Next() {
		attempt, err := scanAttempt(attemptRows)
		if err != nil {
			return domain.DeliveryDetail{}, err
		}
		detail.Attempts = append(detail.Attempts, attempt)
	}
	return detail, attemptRows.Err()
}

func (r *MySQLTaskRepository) RetryDelivery(ctx context.Context, id string, requestedAt time.Time) (domain.Delivery, error) {
	return r.resetDeliveryState(ctx, id, requestedAt, false)
}

func (r *MySQLTaskRepository) ReplayDelivery(ctx context.Context, id string, requestedAt time.Time) (domain.Delivery, error) {
	return r.resetDeliveryState(ctx, id, requestedAt, true)
}

func (r *MySQLTaskRepository) CancelDelivery(ctx context.Context, id string, requestedAt time.Time) (domain.Delivery, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.Delivery{}, err
	}
	defer rollback(tx)
	row := tx.QueryRowContext(ctx, "SELECT id, app_id, task_id, outbox_id, channel_type, state, idempotency_key, attempt_count, max_attempts, last_http_status, last_error, last_failure_class, claimed_by, next_attempt_at, claimed_at, last_attempt_at, succeeded_at, dead_lettered_at, created_at, updated_at FROM webhook_deliveries WHERE id = ? FOR UPDATE", id)
	delivery, err := scanDeliveryRow(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.Delivery{}, ErrDeliveryNotFound
		}
		return domain.Delivery{}, err
	}
	if delivery.State == domain.DeliveryStateProcessing || delivery.State == domain.DeliveryStateSucceeded {
		return domain.Delivery{}, ErrDeliveryConflict
	}
	if _, err := tx.ExecContext(ctx, "UPDATE webhook_deliveries SET state = ?, last_error = ?, last_failure_class = ?, claimed_by = '', claimed_at = NULL, updated_at = ? WHERE id = ?", domain.DeliveryStateCancelled, domain.FailureClassCancelled, domain.FailureClassCancelled, requestedAt, id); err != nil {
		return domain.Delivery{}, err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE webhook_tasks SET status = ?, last_error = ?, updated_at = ? WHERE id = ?", domain.StatusCancelled, domain.FailureClassCancelled, requestedAt, delivery.TaskID); err != nil {
		return domain.Delivery{}, err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE outbox_events SET status = ?, last_error = ?, processing_started_at = NULL, updated_at = ? WHERE id = ?", domain.OutboxStatusCancelled, domain.FailureClassCancelled, requestedAt, delivery.OutboxID); err != nil {
		return domain.Delivery{}, err
	}
	delivery.State = domain.DeliveryStateCancelled
	delivery.LastError = domain.FailureClassCancelled
	delivery.LastFailureClass = domain.FailureClassCancelled
	delivery.ClaimedBy = ""
	delivery.ClaimedAt = nil
	delivery.UpdatedAt = requestedAt
	if err := tx.Commit(); err != nil {
		return domain.Delivery{}, err
	}
	return delivery, nil
}

func (r *MySQLTaskRepository) ReplayDeadLetters(ctx context.Context, input domain.ReplayDeadLettersInput) (domain.ReplayDeadLettersResult, error) {
	if input.Limit <= 0 {
		input.Limit = 50
	}
	if input.Limit > 200 {
		input.Limit = 200
	}
	query := "SELECT id, app_id, task_id, outbox_id, channel_type, state, idempotency_key, attempt_count, max_attempts, last_http_status, last_error, last_failure_class, claimed_by, next_attempt_at, claimed_at, last_attempt_at, succeeded_at, dead_lettered_at, created_at, updated_at FROM webhook_deliveries WHERE state = ?"
	args := []any{domain.DeliveryStateDeadLetter}
	if input.AppID != "" {
		query += " AND app_id = ?"
		args = append(args, input.AppID)
	}
	query += " ORDER BY updated_at ASC LIMIT ?"
	args = append(args, input.Limit)
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return domain.ReplayDeadLettersResult{}, err
	}
	defer func() { _ = rows.Close() }()
	deliveries := make([]domain.Delivery, 0)
	for rows.Next() {
		delivery, err := scanDeliveryRow(rows)
		if err != nil {
			return domain.ReplayDeadLettersResult{}, err
		}
		deliveries = append(deliveries, delivery)
	}
	if err := rows.Err(); err != nil {
		return domain.ReplayDeadLettersResult{}, err
	}
	result := domain.ReplayDeadLettersResult{Items: make([]domain.ReplayDeadLetterItemResult, 0, len(deliveries))}
	for _, delivery := range deliveries {
		reset, err := r.ReplayDelivery(ctx, delivery.ID, input.RequestedAt)
		if err != nil {
			result.Items = append(result.Items, domain.ReplayDeadLetterItemResult{DeliveryID: delivery.ID, TaskID: delivery.TaskID, Status: domain.ReplayItemFailed, Error: err.Error()})
			result.Failed++
			continue
		}
		result.Items = append(result.Items, domain.ReplayDeadLetterItemResult{DeliveryID: reset.ID, TaskID: reset.TaskID, Status: domain.ReplayItemReplayed, Delivery: &reset})
		result.Replayed++
	}
	return result, nil
}

func (r *MySQLTaskRepository) Cleanup(ctx context.Context, input domain.CleanupInput) (domain.CleanupResult, error) {
	if input.Limit <= 0 {
		input.Limit = 100
	}
	if input.Limit > 1000 {
		input.Limit = 1000
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.CleanupResult{}, err
	}
	defer rollback(tx)
	rows, err := tx.QueryContext(ctx, "SELECT id, task_id, outbox_id FROM webhook_deliveries WHERE state IN (?, ?, ?) AND updated_at < ? ORDER BY updated_at ASC LIMIT ? FOR UPDATE", domain.DeliveryStateSucceeded, domain.DeliveryStateDeadLetter, domain.DeliveryStateCancelled, input.Cutoff, input.Limit)
	if err != nil {
		return domain.CleanupResult{}, err
	}
	type candidate struct{ deliveryID, taskID, outboxID string }
	candidates := make([]candidate, 0)
	for rows.Next() {
		var item candidate
		if err := rows.Scan(&item.deliveryID, &item.taskID, &item.outboxID); err != nil {
			_ = rows.Close()
			return domain.CleanupResult{}, err
		}
		candidates = append(candidates, item)
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return domain.CleanupResult{}, err
	}
	result := domain.CleanupResult{DryRun: input.DryRun, Cutoff: input.Cutoff, Limit: input.Limit, TerminalCandidates: len(candidates), Deliveries: len(candidates), OutboxEvents: len(candidates), Tasks: len(candidates)}
	if len(candidates) == 0 {
		if err := tx.Commit(); err != nil {
			return domain.CleanupResult{}, err
		}
		return result, nil
	}
	deliveryIDs := make([]string, 0, len(candidates))
	taskIDs := make([]string, 0, len(candidates))
	outboxIDs := make([]string, 0, len(candidates))
	for _, item := range candidates {
		deliveryIDs = append(deliveryIDs, item.deliveryID)
		taskIDs = append(taskIDs, item.taskID)
		outboxIDs = append(outboxIDs, item.outboxID)
	}
	attemptCount, err := countByInTx(ctx, tx, "SELECT COUNT(*) FROM webhook_delivery_attempts WHERE delivery_id IN (%s)", deliveryIDs)
	if err != nil {
		return domain.CleanupResult{}, err
	}
	result.Attempts = attemptCount
	if input.DryRun {
		if err := tx.Commit(); err != nil {
			return domain.CleanupResult{}, err
		}
		return result, nil
	}
	if result.Attempts, err = execDeleteIn(ctx, tx, "DELETE FROM webhook_delivery_attempts WHERE delivery_id IN (%s)", deliveryIDs); err != nil {
		return domain.CleanupResult{}, err
	}
	if result.Deliveries, err = execDeleteIn(ctx, tx, "DELETE FROM webhook_deliveries WHERE id IN (%s)", deliveryIDs); err != nil {
		return domain.CleanupResult{}, err
	}
	if result.OutboxEvents, err = execDeleteIn(ctx, tx, "DELETE FROM outbox_events WHERE id IN (%s)", outboxIDs); err != nil {
		return domain.CleanupResult{}, err
	}
	if result.Tasks, err = execDeleteIn(ctx, tx, "DELETE FROM webhook_tasks WHERE id IN (%s)", taskIDs); err != nil {
		return domain.CleanupResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.CleanupResult{}, err
	}
	return result, nil
}

func (r *MySQLTaskRepository) resetDeliveryState(ctx context.Context, id string, requestedAt time.Time, replay bool) (domain.Delivery, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.Delivery{}, err
	}
	defer rollback(tx)
	row := tx.QueryRowContext(ctx, "SELECT id, app_id, task_id, outbox_id, channel_type, state, idempotency_key, attempt_count, max_attempts, last_http_status, last_error, last_failure_class, claimed_by, next_attempt_at, claimed_at, last_attempt_at, succeeded_at, dead_lettered_at, created_at, updated_at FROM webhook_deliveries WHERE id = ? FOR UPDATE", id)
	delivery, err := scanDeliveryRow(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.Delivery{}, ErrDeliveryNotFound
		}
		return domain.Delivery{}, err
	}
	if delivery.State == domain.DeliveryStateProcessing {
		return domain.Delivery{}, ErrDeliveryConflict
	}
	if delivery.State == domain.DeliveryStateSucceeded {
		return domain.Delivery{}, ErrDeliveryDuplicateSuppressed
	}
	if delivery.State == domain.DeliveryStateCancelled {
		return domain.Delivery{}, ErrDeliveryConflict
	}
	if _, err := tx.ExecContext(ctx, "UPDATE webhook_deliveries SET state = ?, next_attempt_at = ?, claimed_by = '', claimed_at = NULL, dead_lettered_at = NULL, last_error = '', last_failure_class = '', attempt_count = CASE WHEN ? THEN 0 ELSE attempt_count END, updated_at = ? WHERE id = ?", domain.DeliveryStatePending, requestedAt, replay, requestedAt, id); err != nil {
		return domain.Delivery{}, err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE webhook_tasks SET status = ?, last_error = '', retry_count = CASE WHEN ? THEN 0 ELSE retry_count END, updated_at = ? WHERE id = ?", domain.StatusPending, replay, requestedAt, delivery.TaskID); err != nil {
		return domain.Delivery{}, err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE outbox_events SET status = ?, last_error = '', processing_started_at = NULL, updated_at = ? WHERE id = ?", domain.OutboxStatusPending, requestedAt, delivery.OutboxID); err != nil {
		return domain.Delivery{}, err
	}
	delivery.State = domain.DeliveryStatePending
	delivery.NextAttemptAt = requestedAt
	delivery.ClaimedBy = ""
	delivery.ClaimedAt = nil
	delivery.DeadLetteredAt = nil
	delivery.LastError = ""
	delivery.LastFailureClass = ""
	if replay {
		delivery.AttemptCount = 0
	}
	delivery.UpdatedAt = requestedAt
	if err := tx.Commit(); err != nil {
		return domain.Delivery{}, err
	}
	return delivery, nil
}

func scanDeliveryJoin(scanner interface{ Scan(dest ...any) error }) (domain.DeliveryJob, error) {
	var job domain.DeliveryJob
	var payloadJSON []byte
	var dedupeKey sql.NullString
	if err := scanner.Scan(&job.Delivery.ID, &job.Delivery.AppID, &job.Delivery.TaskID, &job.Delivery.OutboxID, &job.Delivery.ChannelType, &job.Delivery.State, &job.Delivery.IdempotencyKey, &job.Delivery.AttemptCount, &job.Delivery.MaxAttempts, &job.Delivery.LastHTTPStatus, &job.Delivery.LastError, &job.Delivery.LastFailureClass, &job.Delivery.ClaimedBy, &job.Delivery.NextAttemptAt, &job.Delivery.ClaimedAt, &job.Delivery.LastAttemptAt, &job.Delivery.SucceededAt, &job.Delivery.DeadLetteredAt, &job.Delivery.CreatedAt, &job.Delivery.UpdatedAt, &job.Outbox.ID, &job.Outbox.AppID, &job.Outbox.TaskID, &job.Outbox.Topic, &job.Outbox.Status, &job.Outbox.LastError, &job.Outbox.CreatedAt, &job.Outbox.UpdatedAt, &job.Outbox.ProcessingStartedAt, &job.Outbox.CompletedAt, &job.Task.ID, &job.Task.AppID, &job.Task.TargetURL, &dedupeKey, &payloadJSON, &job.Task.Status, &job.Task.MaxRetries, &job.Task.RetryCount, &job.Task.LastError, &job.Task.CreatedAt, &job.Task.UpdatedAt); err != nil {
		return domain.DeliveryJob{}, err
	}
	job.Task.DedupeKey = dedupeKey.String
	payload, err := decodePayload(payloadJSON)
	if err != nil {
		return domain.DeliveryJob{}, err
	}
	job.Task.Payload = payload
	return job, nil
}

func scanDeliverySummary(scanner interface{ Scan(dest ...any) error }) (domain.DeliverySummary, error) {
	var item domain.DeliverySummary
	if err := scanner.Scan(&item.ID, &item.AppID, &item.TaskID, &item.OutboxID, &item.ChannelType, &item.State, &item.IdempotencyKey, &item.AttemptCount, &item.MaxAttempts, &item.LastHTTPStatus, &item.LastError, &item.LastFailureClass, &item.ClaimedBy, &item.NextAttemptAt, &item.ClaimedAt, &item.LastAttemptAt, &item.SucceededAt, &item.DeadLetteredAt, &item.CreatedAt, &item.UpdatedAt, &item.TargetURL, &item.TaskStatus); err != nil {
		return domain.DeliverySummary{}, err
	}
	return item, nil
}

func scanDeliveryDetailRow(scanner interface{ Scan(dest ...any) error }) (domain.DeliveryDetail, error) {
	var detail domain.DeliveryDetail
	var payloadJSON []byte
	var dedupeKey sql.NullString
	if err := scanner.Scan(&detail.Delivery.ID, &detail.Delivery.AppID, &detail.Delivery.TaskID, &detail.Delivery.OutboxID, &detail.Delivery.ChannelType, &detail.Delivery.State, &detail.Delivery.IdempotencyKey, &detail.Delivery.AttemptCount, &detail.Delivery.MaxAttempts, &detail.Delivery.LastHTTPStatus, &detail.Delivery.LastError, &detail.Delivery.LastFailureClass, &detail.Delivery.ClaimedBy, &detail.Delivery.NextAttemptAt, &detail.Delivery.ClaimedAt, &detail.Delivery.LastAttemptAt, &detail.Delivery.SucceededAt, &detail.Delivery.DeadLetteredAt, &detail.Delivery.CreatedAt, &detail.Delivery.UpdatedAt, &detail.Outbox.ID, &detail.Outbox.AppID, &detail.Outbox.TaskID, &detail.Outbox.Topic, &detail.Outbox.Status, &detail.Outbox.LastError, &detail.Outbox.CreatedAt, &detail.Outbox.UpdatedAt, &detail.Outbox.ProcessingStartedAt, &detail.Outbox.CompletedAt, &detail.Task.ID, &detail.Task.AppID, &detail.Task.TargetURL, &dedupeKey, &payloadJSON, &detail.Task.Status, &detail.Task.MaxRetries, &detail.Task.RetryCount, &detail.Task.LastError, &detail.Task.CreatedAt, &detail.Task.UpdatedAt); err != nil {
		return domain.DeliveryDetail{}, err
	}
	detail.Task.DedupeKey = dedupeKey.String
	payload, err := decodePayload(payloadJSON)
	if err != nil {
		return domain.DeliveryDetail{}, err
	}
	detail.Task.Payload = payload
	return detail, nil
}

func scanAttempt(scanner interface{ Scan(dest ...any) error }) (domain.DeliveryAttempt, error) {
	var attempt domain.DeliveryAttempt
	if err := scanner.Scan(&attempt.ID, &attempt.DeliveryID, &attempt.TaskID, &attempt.AttemptNumber, &attempt.State, &attempt.FailureClass, &attempt.IdempotencyKey, &attempt.HTTPStatus, &attempt.ErrorMessage, &attempt.StartedAt, &attempt.FinishedAt, &attempt.CreatedAt, &attempt.UpdatedAt); err != nil {
		return domain.DeliveryAttempt{}, err
	}
	return attempt, nil
}

func scanDeliveryRow(scanner interface{ Scan(dest ...any) error }) (domain.Delivery, error) {
	var delivery domain.Delivery
	if err := scanner.Scan(&delivery.ID, &delivery.AppID, &delivery.TaskID, &delivery.OutboxID, &delivery.ChannelType, &delivery.State, &delivery.IdempotencyKey, &delivery.AttemptCount, &delivery.MaxAttempts, &delivery.LastHTTPStatus, &delivery.LastError, &delivery.LastFailureClass, &delivery.ClaimedBy, &delivery.NextAttemptAt, &delivery.ClaimedAt, &delivery.LastAttemptAt, &delivery.SucceededAt, &delivery.DeadLetteredAt, &delivery.CreatedAt, &delivery.UpdatedAt); err != nil {
		return domain.Delivery{}, err
	}
	return delivery, nil
}

func (r *MySQLTaskRepository) RecordAuditLog(ctx context.Context, log domain.AuditLog) error {
	detailsJSON, err := json.Marshal(log.Details)
	if err != nil {
		return fmt.Errorf("marshal audit details: %w", err)
	}
	_, err = r.db.ExecContext(ctx, "INSERT INTO audit_logs (id, actor, action, resource_type, resource_id, app_id, details, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)", log.ID, log.Actor, log.Action, log.ResourceType, log.ResourceID, nullableString(log.AppID), string(detailsJSON), log.CreatedAt)
	return err
}

func (r *MySQLTaskRepository) ListAuditLogs(ctx context.Context, filter domain.AuditLogFilter) ([]domain.AuditLog, error) {
	if filter.Limit <= 0 {
		filter.Limit = 50
	}
	if filter.Limit > 200 {
		filter.Limit = 200
	}
	query := "SELECT id, actor, action, resource_type, resource_id, app_id, details, created_at FROM audit_logs"
	args := make([]any, 0, 4)
	conds := make([]string, 0, 3)
	if filter.AppID != "" {
		conds = append(conds, "app_id = ?")
		args = append(args, filter.AppID)
	}
	if filter.Action != "" {
		conds = append(conds, "action = ?")
		args = append(args, filter.Action)
	}
	if filter.ResourceType != "" {
		conds = append(conds, "resource_type = ?")
		args = append(args, filter.ResourceType)
	}
	if len(conds) > 0 {
		// #nosec G202 -- conditions are fixed literals selected by this function; all values stay parameterized.
		query += " WHERE " + strings.Join(conds, " AND ")
	}
	query += " ORDER BY created_at DESC LIMIT ?"
	args = append(args, filter.Limit)
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	logs := make([]domain.AuditLog, 0)
	for rows.Next() {
		log, err := scanAuditLog(rows)
		if err != nil {
			return nil, err
		}
		logs = append(logs, log)
	}
	return logs, rows.Err()
}

func scanAuditLog(scanner interface{ Scan(dest ...any) error }) (domain.AuditLog, error) {
	var log domain.AuditLog
	var appID sql.NullString
	var detailsJSON []byte
	if err := scanner.Scan(&log.ID, &log.Actor, &log.Action, &log.ResourceType, &log.ResourceID, &appID, &detailsJSON, &log.CreatedAt); err != nil {
		return domain.AuditLog{}, err
	}
	log.AppID = appID.String
	if len(detailsJSON) > 0 {
		if err := json.Unmarshal(detailsJSON, &log.Details); err != nil {
			return domain.AuditLog{}, fmt.Errorf("decode audit details: %w", err)
		}
	}
	return log, nil
}

func decodePayload(input []byte) (map[string]any, error) {
	if len(input) == 0 {
		return map[string]any{}, nil
	}
	var payload map[string]any
	if err := json.Unmarshal(input, &payload); err != nil {
		return nil, fmt.Errorf("decode payload: %w", err)
	}
	return payload, nil
}

func nullableString(value string) any {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return value
}

func isDuplicateKeyError(err error) bool {
	var mysqlErr *mysqlDriver.MySQLError
	return errors.As(err, &mysqlErr) && mysqlErr.Number == 1062
}

func countByInTx(ctx context.Context, tx *sql.Tx, format string, ids []string) (int, error) {
	query, args := queryWithStringIn(format, ids)
	var count int
	if err := tx.QueryRowContext(ctx, query, args...).Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

func execDeleteIn(ctx context.Context, tx *sql.Tx, format string, ids []string) (int, error) {
	query, args := queryWithStringIn(format, ids)
	result, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, err
	}
	count, _ := result.RowsAffected()
	return int(count), nil
}

func queryWithStringIn(format string, ids []string) (string, []any) {
	placeholders := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		placeholders[i] = "?"
		args[i] = id
	}
	return fmt.Sprintf(format, strings.Join(placeholders, ",")), args
}

func rollback(tx *sql.Tx) { _ = tx.Rollback() }
