package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"gonotify/internal/domain"
	"gonotify/internal/pressure"
	"gonotify/internal/repository"
)

var errGeneratorFailed = errors.New("generator failed")

func TestTaskServiceCreateAndGetWebhook(t *testing.T) {
	repo := repository.NewMemoryTaskRepository()
	svc := NewTaskService(repo, SequenceIDGenerator("task_svc_1"), SequenceIDGenerator("outbox_svc_1"), SequenceIDGenerator("delivery_svc_1"))

	created, err := svc.CreateWebhook(context.Background(), CreateWebhookInput{TargetURL: "https://example.com/callback", Payload: map[string]any{"order_id": "1001"}, MaxRetries: 4})
	if err != nil {
		t.Fatalf("expected create success, got error: %v", err)
	}
	if created.ID != "task_svc_1" {
		t.Fatalf("expected id task_svc_1, got %q", created.ID)
	}
	if created.AppID != "app-default" {
		t.Fatalf("expected default app id, got %q", created.AppID)
	}
	if created.Status != "pending" {
		t.Fatalf("expected status pending, got %q", created.Status)
	}
	loaded, err := svc.GetWebhook(context.Background(), "task_svc_1")
	if err != nil {
		t.Fatalf("expected get success, got error: %v", err)
	}
	if loaded.TargetURL != "https://example.com/callback" {
		t.Fatalf("expected target url preserved, got %q", loaded.TargetURL)
	}
	if loaded.MaxRetries != 4 {
		t.Fatalf("expected max retries 4, got %d", loaded.MaxRetries)
	}
	outbox, err := repo.GetOutboxByID(context.Background(), "outbox_svc_1")
	if err != nil {
		t.Fatalf("expected outbox persisted, got error: %v", err)
	}
	if outbox.TaskID != "task_svc_1" {
		t.Fatalf("expected outbox linked to task_svc_1, got %q", outbox.TaskID)
	}
	delivery, err := repo.GetDeliveryByID(context.Background(), "delivery_svc_1")
	if err != nil {
		t.Fatalf("expected delivery persisted, got error: %v", err)
	}
	if delivery.TaskID != "task_svc_1" {
		t.Fatalf("expected delivery linked to task_svc_1, got %q", delivery.TaskID)
	}
	if delivery.IdempotencyKey != "task_svc_1" {
		t.Fatalf("expected stable idempotency key, got %q", delivery.IdempotencyKey)
	}
}

func TestTaskServiceRejectsMaxRetriesAboveConfiguredCap(t *testing.T) {
	repo := repository.NewMemoryTaskRepository()
	svc := NewTaskService(repo, StaticIDGenerator("task_retry_cap"), StaticIDGenerator("outbox_retry_cap"), StaticIDGenerator("delivery_retry_cap")).
		WithMaxRetriesLimit(5)
	_, err := svc.CreateWebhook(context.Background(), CreateWebhookInput{TargetURL: "https://example.com/callback", Payload: map[string]any{"order_id": "1001"}, MaxRetries: 6})
	if !errors.Is(err, ErrInvalidMaxRetries) {
		t.Fatalf("expected invalid max retries error, got %v", err)
	}
}

func TestTaskServiceDefaultMaxRetriesRespectsConfiguredCap(t *testing.T) {
	repo := repository.NewMemoryTaskRepository()
	svc := NewTaskService(repo, StaticIDGenerator("task_default_retry_cap"), StaticIDGenerator("outbox_default_retry_cap"), StaticIDGenerator("delivery_default_retry_cap")).
		WithMaxRetriesLimit(2)
	task, err := svc.CreateWebhook(context.Background(), CreateWebhookInput{TargetURL: "https://example.com/callback", Payload: map[string]any{"order_id": "1001"}})
	if err != nil {
		t.Fatalf("CreateWebhook() error = %v", err)
	}
	if task.MaxRetries != 2 {
		t.Fatalf("expected default max retries to respect cap 2, got %d", task.MaxRetries)
	}
}

func TestTaskServiceReturnsGeneratorErrorsWithoutPanic(t *testing.T) {
	repo := repository.NewMemoryTaskRepository()
	failing := func() (string, error) { return "", errGeneratorFailed }
	svc := NewTaskService(repo, failing, StaticIDGenerator("outbox_unused"), StaticIDGenerator("delivery_unused"))
	_, err := svc.CreateWebhook(context.Background(), CreateWebhookInput{TargetURL: "https://example.com/callback", Payload: map[string]any{"order_id": "1001"}})
	if !errors.Is(err, errGeneratorFailed) {
		t.Fatalf("expected generator error, got %v", err)
	}
}

func TestTaskServiceDeepCopiesNestedPayload(t *testing.T) {
	repo := repository.NewMemoryTaskRepository()
	svc := NewTaskService(repo, StaticIDGenerator("task_deep_copy"), StaticIDGenerator("outbox_deep_copy"), StaticIDGenerator("delivery_deep_copy"))
	nested := map[string]any{"items": []any{map[string]any{"sku": "original"}}}
	created, err := svc.CreateWebhook(context.Background(), CreateWebhookInput{TargetURL: "https://example.com/callback", Payload: nested})
	if err != nil {
		t.Fatalf("CreateWebhook() error = %v", err)
	}
	nested["items"].([]any)[0].(map[string]any)["sku"] = "mutated"
	loaded, err := repo.GetByID(context.Background(), created.ID)
	if err != nil {
		t.Fatalf("GetByID() error = %v", err)
	}
	got := loaded.Payload["items"].([]any)[0].(map[string]any)["sku"]
	if got != "original" {
		t.Fatalf("expected nested payload to be deep-copied, got %v", got)
	}
}

func TestTaskServiceBatchCreateAllowsPartialSuccessAndDedupe(t *testing.T) {
	repo := repository.NewMemoryTaskRepository()
	svc := NewTaskService(repo,
		SequenceIDGenerator("task_created", "task_duplicate_candidate"),
		SequenceIDGenerator("outbox_created", "outbox_duplicate_candidate"),
		SequenceIDGenerator("delivery_created", "delivery_duplicate_candidate"),
	).WithBatchIDGenerator(StaticIDGenerator("batch_1"))

	result, err := svc.BatchCreateWebhook(context.Background(), BatchCreateWebhookInput{Items: []BatchCreateWebhookItemInput{
		{ClientID: "ok-1", TargetURL: "https://example.com/callback", Payload: map[string]any{"order_id": "1001"}, DedupeKey: "order-1001"},
		{ClientID: "bad-url", TargetURL: "not-a-url", Payload: map[string]any{"order_id": "1002"}, DedupeKey: "order-1002"},
		{ClientID: "dup-1", TargetURL: "https://example.com/callback", Payload: map[string]any{"order_id": "1001"}, DedupeKey: "order-1001"},
	}})
	if err != nil {
		t.Fatalf("BatchCreateWebhook() error = %v", err)
	}
	if result.BatchID != "batch_1" {
		t.Fatalf("expected batch id from generator, got %q", result.BatchID)
	}
	if len(result.Items) != 3 {
		t.Fatalf("expected 3 item results, got %d", len(result.Items))
	}
	if result.Items[0].Status != "created" || result.Items[0].TaskID != "task_created" {
		t.Fatalf("unexpected created result: %#v", result.Items[0])
	}
	if result.Items[1].Status != "rejected" || result.Items[1].Error == "" {
		t.Fatalf("expected rejected invalid item, got %#v", result.Items[1])
	}
	if result.Items[2].Status != "duplicate" || result.Items[2].TaskID != "task_created" {
		t.Fatalf("expected duplicate to return original task, got %#v", result.Items[2])
	}
	stored, err := repo.GetByID(context.Background(), "task_created")
	if err != nil {
		t.Fatalf("GetByID() error = %v", err)
	}
	if stored.DedupeKey != "order-1001" {
		t.Fatalf("expected stored dedupe key, got %q", stored.DedupeKey)
	}
}

func TestTaskServiceRejectsInvalidURL(t *testing.T) {
	svc := NewTaskService(repository.NewMemoryTaskRepository(), StaticIDGenerator("task_svc_invalid"), StaticIDGenerator("outbox_svc_invalid"), StaticIDGenerator("delivery_svc_invalid"))
	_, err := svc.CreateWebhook(context.Background(), CreateWebhookInput{TargetURL: "not-a-url", Payload: map[string]any{"order_id": "1001"}})
	if err == nil {
		t.Fatal("expected invalid url error, got nil")
	}
}

func TestTaskServiceDedupeKeyIsIsolatedByApp(t *testing.T) {
	repo := repository.NewMemoryTaskRepository()
	now := time.Now().UTC()
	if err := repo.CreateApp(context.Background(), domain.App{ID: "app_a", Name: "A", Status: domain.AppStatusActive, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatalf("CreateApp app_a error = %v", err)
	}
	if err := repo.CreateApp(context.Background(), domain.App{ID: "app_b", Name: "B", Status: domain.AppStatusActive, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatalf("CreateApp app_b error = %v", err)
	}
	svc := NewTaskServiceWithDefaultApp(repo,
		SequenceIDGenerator("task_app_a", "task_app_b", "task_app_a_dup"),
		SequenceIDGenerator("outbox_app_a", "outbox_app_b", "outbox_app_a_dup"),
		SequenceIDGenerator("delivery_app_a", "delivery_app_b", "delivery_app_a_dup"),
		domain.DefaultAppID,
		NewTargetPolicy(TargetPolicyConfig{}),
	)
	ctx := context.Background()
	first, err := svc.CreateWebhook(ctx, CreateWebhookInput{AppID: "app_a", TargetURL: "https://example.com/a", Payload: map[string]any{"id": "1"}, DedupeKey: "same-key"})
	if err != nil {
		t.Fatalf("CreateWebhook app_a error = %v", err)
	}
	second, err := svc.CreateWebhook(ctx, CreateWebhookInput{AppID: "app_b", TargetURL: "https://example.com/b", Payload: map[string]any{"id": "2"}, DedupeKey: "same-key"})
	if err != nil {
		t.Fatalf("CreateWebhook app_b error = %v", err)
	}
	duplicate, err := svc.CreateWebhook(ctx, CreateWebhookInput{AppID: "app_a", TargetURL: "https://example.com/a", Payload: map[string]any{"id": "1"}, DedupeKey: "same-key"})
	if err != nil {
		t.Fatalf("CreateWebhook app_a duplicate error = %v", err)
	}
	if first.ID != "task_app_a" || second.ID != "task_app_b" || duplicate.ID != first.ID {
		t.Fatalf("unexpected dedupe isolation results first=%#v second=%#v duplicate=%#v", first, second, duplicate)
	}
	if first.AppID == second.AppID {
		t.Fatalf("expected distinct app ids, got first=%s second=%s", first.AppID, second.AppID)
	}
}

func TestTaskServiceIngressRateLimitIsAppScoped(t *testing.T) {
	repo := repository.NewMemoryTaskRepository()
	now := time.Now().UTC()
	_ = repo.CreateApp(context.Background(), domain.App{ID: "app_rate_a", Name: "A", Status: domain.AppStatusActive, CreatedAt: now, UpdatedAt: now})
	_ = repo.CreateApp(context.Background(), domain.App{ID: "app_rate_b", Name: "B", Status: domain.AppStatusActive, CreatedAt: now, UpdatedAt: now})
	svc := NewTaskServiceWithDefaultApp(repo,
		SequenceIDGenerator("task_rate_a", "task_rate_b"),
		SequenceIDGenerator("outbox_rate_a", "outbox_rate_b"),
		SequenceIDGenerator("delivery_rate_a", "delivery_rate_b"),
		domain.DefaultAppID,
		NewTargetPolicy(TargetPolicyConfig{}),
	).WithPressureGuard(pressure.NewLocalGuard(), PressureConfig{IngressLimit: 1, HotKeyLimit: 0, Window: time.Minute, DedupeReservationTTL: time.Minute})
	ctx := context.Background()
	if _, err := svc.CreateWebhook(ctx, CreateWebhookInput{AppID: "app_rate_a", TargetURL: "https://example.com/a", Payload: map[string]any{"id": "1"}}); err != nil {
		t.Fatalf("expected first app_rate_a create allowed, got %v", err)
	}
	_, err := svc.CreateWebhook(ctx, CreateWebhookInput{AppID: "app_rate_a", TargetURL: "https://example.com/a2", Payload: map[string]any{"id": "2"}})
	if !errors.Is(err, ErrBackpressure) {
		t.Fatalf("expected app_rate_a second create backpressure, got %v", err)
	}
	if _, err := svc.CreateWebhook(ctx, CreateWebhookInput{AppID: "app_rate_b", TargetURL: "https://example.com/b", Payload: map[string]any{"id": "3"}}); err != nil {
		t.Fatalf("expected app_rate_b to have independent rate bucket, got %v", err)
	}
}
