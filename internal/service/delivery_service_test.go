package service

import (
	"context"
	"testing"
	"time"

	"gonotify/internal/domain"
	"gonotify/internal/repository"
)

func TestDeliveryServiceCancelAndReplayDeadLetters(t *testing.T) {
	repo := repository.NewMemoryTaskRepository()
	svc := NewDeliveryService(repo)
	now := time.Date(2026, 5, 16, 12, 30, 0, 0, time.UTC)
	pendingTask := domain.WebhookTask{ID: "task_cancel_svc", AppID: domain.DefaultAppID, TargetURL: "https://example.com/cancel", Payload: map[string]any{"id": "cancel"}, Status: domain.StatusPending, MaxRetries: 3, CreatedAt: now, UpdatedAt: now}
	pendingOutbox := domain.OutboxEvent{ID: "outbox_cancel_svc", AppID: domain.DefaultAppID, TaskID: pendingTask.ID, Topic: domain.OutboxTopicWebhookDispatch, Status: domain.OutboxStatusPending, CreatedAt: now, UpdatedAt: now}
	pendingDelivery := domain.Delivery{ID: "delivery_cancel_svc", AppID: domain.DefaultAppID, TaskID: pendingTask.ID, OutboxID: pendingOutbox.ID, ChannelType: domain.ChannelTypeWebhook, State: domain.DeliveryStatePending, IdempotencyKey: pendingTask.ID, MaxAttempts: 4, NextAttemptAt: now, CreatedAt: now, UpdatedAt: now}
	if err := repo.Create(context.Background(), pendingTask, pendingOutbox, pendingDelivery); err != nil {
		t.Fatalf("Create pending error = %v", err)
	}
	cancelled, err := svc.CancelDelivery(context.Background(), pendingDelivery.ID)
	if err != nil {
		t.Fatalf("CancelDelivery() error = %v", err)
	}
	if cancelled.State != domain.DeliveryStateCancelled {
		t.Fatalf("expected cancelled state, got %#v", cancelled)
	}

	deadTask := domain.WebhookTask{ID: "task_dead_svc", AppID: domain.DefaultAppID, TargetURL: "https://example.com/dead", Payload: map[string]any{"id": "dead"}, Status: domain.StatusDeadLetter, MaxRetries: 3, RetryCount: 3, CreatedAt: now, UpdatedAt: now}
	deadOutbox := domain.OutboxEvent{ID: "outbox_dead_svc", AppID: domain.DefaultAppID, TaskID: deadTask.ID, Topic: domain.OutboxTopicWebhookDispatch, Status: domain.OutboxStatusFailed, CreatedAt: now, UpdatedAt: now}
	deadDelivery := domain.Delivery{ID: "delivery_dead_svc", AppID: domain.DefaultAppID, TaskID: deadTask.ID, OutboxID: deadOutbox.ID, ChannelType: domain.ChannelTypeWebhook, State: domain.DeliveryStateDeadLetter, IdempotencyKey: deadTask.ID, AttemptCount: 3, MaxAttempts: 4, NextAttemptAt: now, CreatedAt: now, UpdatedAt: now}
	if err := repo.Create(context.Background(), deadTask, deadOutbox, deadDelivery); err != nil {
		t.Fatalf("Create dead-letter error = %v", err)
	}
	result, err := svc.ReplayDeadLetters(context.Background(), domain.DefaultAppID, 10)
	if err != nil {
		t.Fatalf("ReplayDeadLetters() error = %v", err)
	}
	if result.Replayed != 1 || len(result.Items) != 1 || result.Items[0].Delivery == nil || result.Items[0].Delivery.ID != deadDelivery.ID || result.Items[0].Delivery.State != domain.DeliveryStatePending {
		t.Fatalf("unexpected replay result %#v", result)
	}
}
