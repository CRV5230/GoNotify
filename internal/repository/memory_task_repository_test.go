package repository

import (
	"context"
	"testing"
	"time"

	"gonotify/internal/domain"
)

func TestMemoryTaskRepositoryCreateStoresTaskOutboxAndDelivery(t *testing.T) {
	repo := NewMemoryTaskRepository()
	now := time.Date(2026, 5, 14, 12, 0, 0, 0, time.UTC)
	task := domain.WebhookTask{ID: "task_1", AppID: domain.DefaultAppID, TargetURL: "https://example.com/callback", Payload: map[string]any{"order_id": "1001", "nested": map[string]any{"status": "created"}}, Status: domain.StatusPending, MaxRetries: 3, CreatedAt: now, UpdatedAt: now}
	outbox := domain.OutboxEvent{ID: "outbox_1", AppID: domain.DefaultAppID, TaskID: task.ID, Topic: domain.OutboxTopicWebhookDispatch, Status: domain.OutboxStatusPending, CreatedAt: now, UpdatedAt: now}
	delivery := domain.Delivery{ID: "delivery_1", AppID: domain.DefaultAppID, TaskID: task.ID, OutboxID: outbox.ID, ChannelType: domain.ChannelTypeWebhook, State: domain.DeliveryStatePending, IdempotencyKey: task.ID, AttemptCount: 0, MaxAttempts: 4, NextAttemptAt: now, CreatedAt: now, UpdatedAt: now}
	if err := repo.Create(context.Background(), task, outbox, delivery); err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	task.Payload["order_id"] = "mutated"
	task.Payload["nested"].(map[string]any)["status"] = "mutated"
	storedTask, err := repo.GetByID(context.Background(), "task_1")
	if err != nil {
		t.Fatalf("GetByID() error = %v", err)
	}
	if storedTask.Payload["order_id"] != "1001" {
		t.Fatalf("expected cloned payload, got %#v", storedTask.Payload["order_id"])
	}
	if storedTask.Payload["nested"].(map[string]any)["status"] != "created" {
		t.Fatalf("expected deep-cloned nested payload, got %#v", storedTask.Payload["nested"])
	}
	storedTask.Payload["nested"].(map[string]any)["status"] = "returned-mutated"
	storedTaskAgain, err := repo.GetByID(context.Background(), "task_1")
	if err != nil {
		t.Fatalf("GetByID second read error = %v", err)
	}
	if storedTaskAgain.Payload["nested"].(map[string]any)["status"] != "created" {
		t.Fatalf("expected read clone to protect nested payload, got %#v", storedTaskAgain.Payload["nested"])
	}
	storedOutbox, err := repo.GetOutboxByID(context.Background(), "outbox_1")
	if err != nil {
		t.Fatalf("GetOutboxByID() error = %v", err)
	}
	if storedOutbox.TaskID != "task_1" {
		t.Fatalf("expected task linkage, got %q", storedOutbox.TaskID)
	}
	storedDelivery, err := repo.GetDeliveryByID(context.Background(), "delivery_1")
	if err != nil {
		t.Fatalf("GetDeliveryByID() error = %v", err)
	}
	if storedDelivery.IdempotencyKey != "task_1" {
		t.Fatalf("expected idempotency key task_1, got %q", storedDelivery.IdempotencyKey)
	}
}

func TestMemoryTaskRepositoryCreateIdempotentReturnsExistingDedupeTask(t *testing.T) {
	repo := NewMemoryTaskRepository()
	now := time.Date(2026, 5, 16, 8, 0, 0, 0, time.UTC)
	task := domain.WebhookTask{ID: "task_dedupe_1", AppID: domain.DefaultAppID, TargetURL: "https://example.com/callback", DedupeKey: "order-1", Payload: map[string]any{"order_id": "1"}, Status: domain.StatusPending, MaxRetries: 3, CreatedAt: now, UpdatedAt: now}
	outbox := domain.OutboxEvent{ID: "outbox_dedupe_1", AppID: domain.DefaultAppID, TaskID: task.ID, Topic: domain.OutboxTopicWebhookDispatch, Status: domain.OutboxStatusPending, CreatedAt: now, UpdatedAt: now}
	delivery := domain.Delivery{ID: "delivery_dedupe_1", AppID: domain.DefaultAppID, TaskID: task.ID, OutboxID: outbox.ID, ChannelType: domain.ChannelTypeWebhook, State: domain.DeliveryStatePending, IdempotencyKey: "app-default:order-1", MaxAttempts: 4, NextAttemptAt: now, CreatedAt: now, UpdatedAt: now}
	created, duplicate, err := repo.CreateIdempotent(context.Background(), task, outbox, delivery)
	if err != nil || duplicate || created.ID != task.ID {
		t.Fatalf("expected first idempotent create, task=%#v duplicate=%t err=%v", created, duplicate, err)
	}
	duplicateTask := domain.WebhookTask{ID: "task_dedupe_2", AppID: domain.DefaultAppID, TargetURL: "https://example.com/callback", DedupeKey: "order-1", Payload: map[string]any{"order_id": "1"}, Status: domain.StatusPending, MaxRetries: 3, CreatedAt: now, UpdatedAt: now}
	existing, duplicate, err := repo.CreateIdempotent(context.Background(), duplicateTask, outbox, delivery)
	if err != nil {
		t.Fatalf("duplicate CreateIdempotent() error = %v", err)
	}
	if !duplicate || existing.ID != task.ID {
		t.Fatalf("expected duplicate to return existing task, task=%#v duplicate=%t", existing, duplicate)
	}
}

func TestMemoryTaskRepositoryRecoverStaleDeliveryClosesAttempt(t *testing.T) {
	repo := NewMemoryTaskRepository()
	now := time.Date(2026, 5, 15, 10, 0, 0, 0, time.UTC)
	task := domain.WebhookTask{ID: "task_stale", AppID: domain.DefaultAppID, TargetURL: "https://example.com/callback", Payload: map[string]any{"ok": true}, Status: domain.StatusProcessing, MaxRetries: 3, RetryCount: 1, CreatedAt: now, UpdatedAt: now}
	outbox := domain.OutboxEvent{ID: "outbox_stale", AppID: domain.DefaultAppID, TaskID: task.ID, Topic: domain.OutboxTopicWebhookDispatch, Status: domain.OutboxStatusProcessing, CreatedAt: now, UpdatedAt: now, ProcessingStartedAt: ptrTime(now)}
	claimedAt := now.Add(-2 * time.Minute)
	delivery := domain.Delivery{ID: "delivery_stale", AppID: domain.DefaultAppID, TaskID: task.ID, OutboxID: outbox.ID, ChannelType: domain.ChannelTypeWebhook, State: domain.DeliveryStateProcessing, IdempotencyKey: task.ID, AttemptCount: 1, MaxAttempts: 4, ClaimedBy: "worker-1", ClaimedAt: &claimedAt, LastAttemptAt: &claimedAt, NextAttemptAt: now, CreatedAt: now, UpdatedAt: now}
	if err := repo.Create(context.Background(), task, outbox, delivery); err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	repo.attempts[delivery.ID] = []domain.DeliveryAttempt{{ID: 1, DeliveryID: delivery.ID, TaskID: task.ID, AttemptNumber: 1, State: domain.AttemptStateProcessing, IdempotencyKey: delivery.IdempotencyKey, StartedAt: claimedAt, CreatedAt: claimedAt, UpdatedAt: claimedAt}}
	recoveredAt := now.Add(5 * time.Minute)
	count, err := repo.RecoverStaleDeliveries(context.Background(), recoveredAt.Add(-time.Minute), recoveredAt)
	if err != nil {
		t.Fatalf("RecoverStaleDeliveries() error = %v", err)
	}
	if count != 1 {
		t.Fatalf("expected one recovered delivery, got %d", count)
	}
	detail, err := repo.GetDelivery(context.Background(), delivery.ID)
	if err != nil {
		t.Fatalf("GetDelivery() error = %v", err)
	}
	if detail.Delivery.State != domain.DeliveryStatePending {
		t.Fatalf("expected pending delivery after recovery, got %s", detail.Delivery.State)
	}
	if len(detail.Attempts) == 0 || detail.Attempts[0].State != domain.AttemptStateRecovered {
		t.Fatalf("expected recovered attempt, got %#v", detail.Attempts)
	}
	if err := repo.CompleteDelivery(context.Background(), domain.CompleteDeliveryInput{DeliveryID: delivery.ID, AttemptID: 1, OutboxID: outbox.ID, TaskID: task.ID, CompletedAt: recoveredAt.Add(time.Second), HTTPStatus: 204, ClaimedBy: "worker-1"}); err != ErrDeliveryConflict {
		t.Fatalf("expected stale worker completion to be rejected after recovery, got %v", err)
	}
	detail, err = repo.GetDelivery(context.Background(), delivery.ID)
	if err != nil {
		t.Fatalf("GetDelivery after stale completion error = %v", err)
	}
	if detail.Delivery.State != domain.DeliveryStatePending {
		t.Fatalf("stale completion changed recovered state to %s", detail.Delivery.State)
	}
}

func TestMemoryTaskRepositoryReplayResetsAttemptCounters(t *testing.T) {
	repo := NewMemoryTaskRepository()
	now := time.Date(2026, 5, 15, 11, 0, 0, 0, time.UTC)
	task := domain.WebhookTask{ID: "task_replay", AppID: domain.DefaultAppID, TargetURL: "https://example.com/callback", Payload: map[string]any{"ok": true}, Status: domain.StatusDeadLetter, MaxRetries: 3, RetryCount: 3, CreatedAt: now, UpdatedAt: now}
	outbox := domain.OutboxEvent{ID: "outbox_replay", AppID: domain.DefaultAppID, TaskID: task.ID, Topic: domain.OutboxTopicWebhookDispatch, Status: domain.OutboxStatusFailed, CreatedAt: now, UpdatedAt: now}
	delivery := domain.Delivery{ID: "delivery_replay", AppID: domain.DefaultAppID, TaskID: task.ID, OutboxID: outbox.ID, ChannelType: domain.ChannelTypeWebhook, State: domain.DeliveryStateDeadLetter, IdempotencyKey: task.ID, AttemptCount: 3, MaxAttempts: 4, NextAttemptAt: now, DeadLetteredAt: &now, CreatedAt: now, UpdatedAt: now}
	if err := repo.Create(context.Background(), task, outbox, delivery); err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	got, err := repo.ReplayDelivery(context.Background(), delivery.ID, now.Add(time.Minute))
	if err != nil {
		t.Fatalf("ReplayDelivery() error = %v", err)
	}
	if got.AttemptCount != 0 {
		t.Fatalf("expected replay to reset attempt count, got %d", got.AttemptCount)
	}
	if got.DeadLetteredAt != nil {
		t.Fatalf("expected replay to clear dead_lettered_at, got %#v", got.DeadLetteredAt)
	}
}

func TestMemoryTaskRepositoryCleanupSkipsNonTerminalOldRecords(t *testing.T) {
	repo := NewMemoryTaskRepository()
	old := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	task := domain.WebhookTask{ID: "task_cleanup_pending", AppID: domain.DefaultAppID, TargetURL: "https://example.com/cleanup", Payload: map[string]any{"id": "pending"}, Status: domain.StatusPending, MaxRetries: 3, CreatedAt: old, UpdatedAt: old}
	outbox := domain.OutboxEvent{ID: "outbox_cleanup_pending", AppID: domain.DefaultAppID, TaskID: task.ID, Topic: domain.OutboxTopicWebhookDispatch, Status: domain.OutboxStatusPending, CreatedAt: old, UpdatedAt: old}
	delivery := domain.Delivery{ID: "delivery_cleanup_pending", AppID: domain.DefaultAppID, TaskID: task.ID, OutboxID: outbox.ID, ChannelType: domain.ChannelTypeWebhook, State: domain.DeliveryStatePending, IdempotencyKey: task.ID, MaxAttempts: 4, NextAttemptAt: old, CreatedAt: old, UpdatedAt: old}
	if err := repo.Create(context.Background(), task, outbox, delivery); err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	result, err := repo.Cleanup(context.Background(), domain.CleanupInput{Cutoff: old.Add(24 * time.Hour), DryRun: false, Limit: 10})
	if err != nil {
		t.Fatalf("Cleanup() error = %v", err)
	}
	if result.TerminalCandidates != 0 || result.Tasks != 0 || result.Deliveries != 0 {
		t.Fatalf("expected cleanup to skip non-terminal old record, got %#v", result)
	}
	if _, err := repo.GetByID(context.Background(), task.ID); err != nil {
		t.Fatalf("non-terminal old task should remain, got %v", err)
	}
}

func TestMemoryTaskRepositoryCancelDeliveryPreventsClaim(t *testing.T) {
	repo := NewMemoryTaskRepository()
	now := time.Date(2026, 5, 16, 11, 0, 0, 0, time.UTC)
	task := domain.WebhookTask{ID: "task_cancel", AppID: domain.DefaultAppID, TargetURL: "https://example.com/cancel", Payload: map[string]any{"id": "cancel"}, Status: domain.StatusPending, MaxRetries: 3, CreatedAt: now, UpdatedAt: now}
	outbox := domain.OutboxEvent{ID: "outbox_cancel", AppID: domain.DefaultAppID, TaskID: task.ID, Topic: domain.OutboxTopicWebhookDispatch, Status: domain.OutboxStatusPending, CreatedAt: now, UpdatedAt: now}
	delivery := domain.Delivery{ID: "delivery_cancel", AppID: domain.DefaultAppID, TaskID: task.ID, OutboxID: outbox.ID, ChannelType: domain.ChannelTypeWebhook, State: domain.DeliveryStatePending, IdempotencyKey: task.ID, MaxAttempts: 4, NextAttemptAt: now, CreatedAt: now, UpdatedAt: now}
	if err := repo.Create(context.Background(), task, outbox, delivery); err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	cancelled, err := repo.CancelDelivery(context.Background(), delivery.ID, now.Add(time.Minute))
	if err != nil {
		t.Fatalf("CancelDelivery() error = %v", err)
	}
	if cancelled.State != domain.DeliveryStateCancelled {
		t.Fatalf("expected cancelled state, got %#v", cancelled)
	}
	jobs, err := repo.ClaimDeliveries(context.Background(), "worker", 1, now.Add(2*time.Minute))
	if err != nil {
		t.Fatalf("ClaimDeliveries() error = %v", err)
	}
	if len(jobs) != 0 {
		t.Fatalf("expected cancelled delivery not claimed, got %#v", jobs)
	}
}

func TestMemoryTaskRepositoryPausedAppIsNotClaimedUntilResume(t *testing.T) {
	repo := NewMemoryTaskRepository()
	now := time.Date(2026, 5, 16, 11, 30, 0, 0, time.UTC)
	_ = repo.CreateApp(context.Background(), domain.App{ID: "app_pause", Name: "Pause App", Status: domain.AppStatusActive, CreatedAt: now, UpdatedAt: now})
	task := domain.WebhookTask{ID: "task_pause", AppID: "app_pause", TargetURL: "https://example.com/pause", Payload: map[string]any{"id": "pause"}, Status: domain.StatusPending, MaxRetries: 3, CreatedAt: now, UpdatedAt: now}
	outbox := domain.OutboxEvent{ID: "outbox_pause", AppID: "app_pause", TaskID: task.ID, Topic: domain.OutboxTopicWebhookDispatch, Status: domain.OutboxStatusPending, CreatedAt: now, UpdatedAt: now}
	delivery := domain.Delivery{ID: "delivery_pause", AppID: "app_pause", TaskID: task.ID, OutboxID: outbox.ID, ChannelType: domain.ChannelTypeWebhook, State: domain.DeliveryStatePending, IdempotencyKey: task.ID, MaxAttempts: 4, NextAttemptAt: now, CreatedAt: now, UpdatedAt: now}
	if err := repo.Create(context.Background(), task, outbox, delivery); err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if _, err := repo.SetAppStatus(context.Background(), "app_pause", domain.AppStatusPaused, now.Add(time.Minute)); err != nil {
		t.Fatalf("SetAppStatus paused error = %v", err)
	}
	jobs, err := repo.ClaimDeliveries(context.Background(), "worker", 1, now.Add(2*time.Minute))
	if err != nil {
		t.Fatalf("ClaimDeliveries paused error = %v", err)
	}
	if len(jobs) != 0 {
		t.Fatalf("expected paused app delivery not claimed, got %#v", jobs)
	}
	if _, err := repo.SetAppStatus(context.Background(), "app_pause", domain.AppStatusActive, now.Add(3*time.Minute)); err != nil {
		t.Fatalf("SetAppStatus active error = %v", err)
	}
	jobs, err = repo.ClaimDeliveries(context.Background(), "worker", 1, now.Add(4*time.Minute))
	if err != nil || len(jobs) != 1 {
		t.Fatalf("expected resumed app delivery claimed, jobs=%#v err=%v", jobs, err)
	}
}

func TestMemoryTaskRepositoryCleanupDryRunAndExecute(t *testing.T) {
	repo := NewMemoryTaskRepository()
	old := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	task := domain.WebhookTask{ID: "task_cleanup", AppID: domain.DefaultAppID, TargetURL: "https://example.com/cleanup", DedupeKey: "cleanup-key", Payload: map[string]any{"id": "cleanup"}, Status: domain.StatusSucceeded, MaxRetries: 3, CreatedAt: old, UpdatedAt: old}
	outbox := domain.OutboxEvent{ID: "outbox_cleanup", AppID: domain.DefaultAppID, TaskID: task.ID, Topic: domain.OutboxTopicWebhookDispatch, Status: domain.OutboxStatusCompleted, CreatedAt: old, UpdatedAt: old, CompletedAt: &old}
	delivery := domain.Delivery{ID: "delivery_cleanup", AppID: domain.DefaultAppID, TaskID: task.ID, OutboxID: outbox.ID, ChannelType: domain.ChannelTypeWebhook, State: domain.DeliveryStateSucceeded, IdempotencyKey: "cleanup-key", MaxAttempts: 4, NextAttemptAt: old, SucceededAt: &old, CreatedAt: old, UpdatedAt: old}
	if err := repo.Create(context.Background(), task, outbox, delivery); err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	repo.attempts[delivery.ID] = []domain.DeliveryAttempt{{ID: 1, DeliveryID: delivery.ID, TaskID: task.ID, AttemptNumber: 1, State: domain.AttemptStateSucceeded, IdempotencyKey: delivery.IdempotencyKey, StartedAt: old, FinishedAt: &old, CreatedAt: old, UpdatedAt: old}}
	dry, err := repo.Cleanup(context.Background(), domain.CleanupInput{Cutoff: old.Add(24 * time.Hour), DryRun: true, Limit: 10})
	if err != nil {
		t.Fatalf("Cleanup dry-run error = %v", err)
	}
	if !dry.DryRun || dry.Deliveries != 1 || dry.Attempts != 1 {
		t.Fatalf("unexpected dry-run result %#v", dry)
	}
	if _, err := repo.GetByID(context.Background(), task.ID); err != nil {
		t.Fatalf("dry-run should not delete task: %v", err)
	}
	executed, err := repo.Cleanup(context.Background(), domain.CleanupInput{Cutoff: old.Add(24 * time.Hour), DryRun: false, Limit: 10})
	if err != nil {
		t.Fatalf("Cleanup execute error = %v", err)
	}
	if executed.Deliveries != 1 || executed.Tasks != 1 || executed.OutboxEvents != 1 || executed.Attempts != 1 {
		t.Fatalf("unexpected execute result %#v", executed)
	}
	if _, err := repo.GetByID(context.Background(), task.ID); err != ErrTaskNotFound {
		t.Fatalf("expected task deleted after cleanup, got %v", err)
	}
}

func TestMemoryTaskRepositoryAuditLogRecordsAndFilters(t *testing.T) {
	repo := NewMemoryTaskRepository()
	now := time.Date(2026, 5, 16, 12, 0, 0, 0, time.UTC)
	if err := repo.RecordAuditLog(context.Background(), domain.AuditLog{ID: "audit_1", Actor: "operator", Action: "delivery.cancel", ResourceType: "delivery", ResourceID: "delivery_1", AppID: "app_audit", Details: map[string]any{"state": "cancelled"}, CreatedAt: now}); err != nil {
		t.Fatalf("RecordAuditLog() error = %v", err)
	}
	logs, err := repo.ListAuditLogs(context.Background(), domain.AuditLogFilter{AppID: "app_audit", Limit: 10})
	if err != nil {
		t.Fatalf("ListAuditLogs() error = %v", err)
	}
	if len(logs) != 1 || logs[0].Action != "delivery.cancel" || logs[0].Details["state"] != "cancelled" {
		t.Fatalf("unexpected audit logs %#v", logs)
	}
}
