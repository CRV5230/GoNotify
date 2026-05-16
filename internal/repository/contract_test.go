package repository

import (
	"context"
	"testing"
	"time"

	"gonotify/internal/domain"
)

func TestRepositoryContractMemoryAdapter(t *testing.T) {
	repo := NewMemoryTaskRepository()
	now := time.Date(2026, 5, 15, 13, 0, 0, 0, time.UTC)
	task := domain.WebhookTask{ID: "task_contract", AppID: domain.DefaultAppID, TargetURL: "https://example.com/callback", Payload: map[string]any{"id": "1"}, Status: domain.StatusPending, MaxRetries: 2, CreatedAt: now, UpdatedAt: now}
	outbox := domain.OutboxEvent{ID: "outbox_contract", AppID: domain.DefaultAppID, TaskID: task.ID, Topic: domain.OutboxTopicWebhookDispatch, Status: domain.OutboxStatusPending, CreatedAt: now, UpdatedAt: now}
	delivery := domain.Delivery{ID: "delivery_contract", AppID: domain.DefaultAppID, TaskID: task.ID, OutboxID: outbox.ID, ChannelType: domain.ChannelTypeWebhook, State: domain.DeliveryStatePending, IdempotencyKey: task.ID, AttemptCount: 0, MaxAttempts: 3, NextAttemptAt: now, CreatedAt: now, UpdatedAt: now}
	if err := repo.Create(context.Background(), task, outbox, delivery); err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	jobs, err := repo.ClaimDeliveries(context.Background(), "worker-1", 1, now)
	if err != nil || len(jobs) != 1 {
		t.Fatalf("ClaimDeliveries() jobs=%d err=%v", len(jobs), err)
	}
	if err := repo.FailDelivery(context.Background(), domain.FailDeliveryInput{
		DeliveryID:    delivery.ID,
		AttemptID:     jobs[0].Attempt.ID,
		OutboxID:      outbox.ID,
		TaskID:        task.ID,
		FailedAt:      now.Add(time.Second),
		HTTPStatus:    503,
		ErrorMessage:  "temporary",
		FailureClass:  domain.FailureClassRetryable,
		ShouldRetry:   true,
		NextAttemptAt: now.Add(2 * time.Second),
	}); err != nil {
		t.Fatalf("FailDelivery() error = %v", err)
	}
	jobs, err = repo.ClaimDeliveries(context.Background(), "worker-1", 1, now.Add(3*time.Second))
	if err != nil || len(jobs) != 1 {
		t.Fatalf("ClaimDeliveries retry() jobs=%d err=%v", len(jobs), err)
	}
	if err := repo.CompleteDelivery(context.Background(), domain.CompleteDeliveryInput{
		DeliveryID:  delivery.ID,
		AttemptID:   jobs[0].Attempt.ID,
		OutboxID:    outbox.ID,
		TaskID:      task.ID,
		CompletedAt: now.Add(4 * time.Second),
		HTTPStatus:  202,
	}); err != nil {
		t.Fatalf("CompleteDelivery() error = %v", err)
	}
	detail, err := repo.GetDelivery(context.Background(), delivery.ID)
	if err != nil {
		t.Fatalf("GetDelivery() error = %v", err)
	}
	if detail.Delivery.State != domain.DeliveryStateSucceeded || detail.Delivery.LastHTTPStatus != 202 {
		t.Fatalf("unexpected delivery detail: %#v", detail.Delivery)
	}
	if len(detail.Attempts) != 2 {
		t.Fatalf("expected 2 attempts, got %d", len(detail.Attempts))
	}
}
