package pressure_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	runtimeapp "gonotify/internal/app"
	"gonotify/internal/config"
	"gonotify/internal/domain"
	"gonotify/internal/pressure"
	"gonotify/internal/repository"
	"gonotify/internal/service"
)

func TestBatchCreatePressureBaseline(t *testing.T) {
	repo := repository.NewMemoryTaskRepository()
	svc := service.NewTaskService(repo, service.NewRandomIDGenerator("task_p"), service.NewRandomIDGenerator("outbox_p"), service.NewRandomIDGenerator("delivery_p"))
	items := make([]service.BatchCreateWebhookItemInput, 0, 120)
	for i := 0; i < 120; i++ {
		items = append(items, service.BatchCreateWebhookItemInput{ClientID: fmt.Sprintf("item-%03d", i), TargetURL: "https://example.com/batch", Payload: map[string]any{"i": i}, DedupeKey: fmt.Sprintf("batch-%03d", i)})
	}
	result, err := svc.BatchCreateWebhook(context.Background(), service.BatchCreateWebhookInput{Items: items})
	if err != nil {
		t.Fatalf("BatchCreateWebhook() error = %v", err)
	}
	if len(result.Items) != len(items) {
		t.Fatalf("expected %d results, got %d", len(items), len(result.Items))
	}
	for _, item := range result.Items {
		if item.Status != "created" || item.TaskID == "" {
			t.Fatalf("unexpected batch item result %#v", item)
		}
	}
}

func TestDuplicateStormKeepsSingleDurableTask(t *testing.T) {
	repo := repository.NewMemoryTaskRepository()
	svc := service.NewTaskService(repo, service.NewRandomIDGenerator("task_dup"), service.NewRandomIDGenerator("outbox_dup"), service.NewRandomIDGenerator("delivery_dup"))
	ctx := context.Background()
	const workers = 64
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := svc.CreateWebhook(ctx, service.CreateWebhookInput{TargetURL: "https://example.com/duplicate", Payload: map[string]any{"i": i}, DedupeKey: "storm-key"})
			errs <- err
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("duplicate storm create error = %v", err)
		}
	}
	tasks, err := repo.ListByApp(ctx, domain.TaskFilter{AppID: domain.DefaultAppID, Limit: workers})
	if err != nil {
		t.Fatalf("ListByApp() error = %v", err)
	}
	if len(tasks) != 1 || tasks[0].DedupeKey != "storm-key" {
		t.Fatalf("expected one durable dedupe task, got %#v", tasks)
	}
}

func TestHotTargetPressureIsBoundedAndExplainable(t *testing.T) {
	repo := repository.NewMemoryTaskRepository()
	svc := service.NewTaskService(repo, service.NewRandomIDGenerator("task_hot"), service.NewRandomIDGenerator("outbox_hot"), service.NewRandomIDGenerator("delivery_hot")).
		WithPressureGuard(pressure.NewLocalGuard(), service.PressureConfig{HotKeyLimit: 1, Window: time.Minute, DedupeReservationTTL: time.Minute})
	ctx := context.Background()
	if _, err := svc.CreateWebhook(ctx, service.CreateWebhookInput{TargetURL: "https://hot.example.com/callback", Payload: map[string]any{"n": 1}}); err != nil {
		t.Fatalf("expected first hot target create allowed, got %v", err)
	}
	_, err := svc.CreateWebhook(ctx, service.CreateWebhookInput{TargetURL: "https://hot.example.com/callback", Payload: map[string]any{"n": 2}})
	if !errors.Is(err, service.ErrBackpressure) {
		t.Fatalf("expected hot target backpressure, got %v", err)
	}
}

func TestRedisUnavailableAndStateLossDoNotBreakMySQLTruth(t *testing.T) {
	repo := repository.NewMemoryTaskRepository()
	ctx := context.Background()
	redisDown := pressure.NewRedisGuard(pressure.RedisConfig{Addr: "127.0.0.1:1", Timeout: time.Millisecond, Prefix: "pressure-test"})
	svc := service.NewTaskService(repo, service.NewRandomIDGenerator("task_redis"), service.NewRandomIDGenerator("outbox_redis"), service.NewRandomIDGenerator("delivery_redis")).
		WithPressureGuard(redisDown, service.PressureConfig{IngressLimit: 1, HotKeyLimit: 1, Window: time.Minute, DedupeReservationTTL: time.Minute})
	created, err := svc.CreateWebhook(ctx, service.CreateWebhookInput{TargetURL: "https://example.com/redis", Payload: map[string]any{"id": "redis"}, DedupeKey: "redis-key"})
	if err != nil {
		t.Fatalf("Redis unavailable should not block durable create, got %v", err)
	}
	// Simulate Redis flush/restart by switching to a fresh local guard. Durable MySQL/memory dedupe truth must still win.
	svc.WithPressureGuard(pressure.NewLocalGuard(), service.PressureConfig{IngressLimit: 0, HotKeyLimit: 0, Window: time.Minute, DedupeReservationTTL: time.Minute})
	duplicate, err := svc.CreateWebhook(ctx, service.CreateWebhookInput{TargetURL: "https://example.com/redis", Payload: map[string]any{"id": "redis-dup"}, DedupeKey: "redis-key"})
	if err != nil {
		t.Fatalf("duplicate after Redis state loss error = %v", err)
	}
	if duplicate.ID != created.ID {
		t.Fatalf("expected durable dedupe to return %s, got %s", created.ID, duplicate.ID)
	}
}

func TestWorkerRestartRecoveryDrill(t *testing.T) {
	repo := repository.NewMemoryTaskRepository()
	now := time.Date(2026, 5, 16, 14, 0, 0, 0, time.UTC)
	claimedAt := now.Add(-2 * time.Minute)
	task := domain.WebhookTask{ID: "task_recovery_drill", AppID: domain.DefaultAppID, TargetURL: "https://example.com/recovery", Payload: map[string]any{"id": "recovery"}, Status: domain.StatusProcessing, MaxRetries: 3, RetryCount: 1, CreatedAt: now, UpdatedAt: now}
	outbox := domain.OutboxEvent{ID: "outbox_recovery_drill", AppID: domain.DefaultAppID, TaskID: task.ID, Topic: domain.OutboxTopicWebhookDispatch, Status: domain.OutboxStatusProcessing, CreatedAt: now, UpdatedAt: now, ProcessingStartedAt: &claimedAt}
	delivery := domain.Delivery{ID: "delivery_recovery_drill", AppID: domain.DefaultAppID, TaskID: task.ID, OutboxID: outbox.ID, ChannelType: domain.ChannelTypeWebhook, State: domain.DeliveryStateProcessing, IdempotencyKey: task.ID, AttemptCount: 1, MaxAttempts: 4, ClaimedBy: "worker-crashed", ClaimedAt: &claimedAt, LastAttemptAt: &claimedAt, NextAttemptAt: now, CreatedAt: now, UpdatedAt: now}
	if err := repo.Create(ctxWithNoDeadline(), task, outbox, delivery); err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	count, err := repo.RecoverStaleDeliveries(context.Background(), now.Add(-time.Minute), now)
	if err != nil {
		t.Fatalf("RecoverStaleDeliveries() error = %v", err)
	}
	if count != 1 {
		t.Fatalf("expected one stale delivery recovered, got %d", count)
	}
	detail, err := repo.GetDelivery(context.Background(), delivery.ID)
	if err != nil {
		t.Fatalf("GetDelivery() error = %v", err)
	}
	if detail.Delivery.State != domain.DeliveryStatePending || detail.Task.Status != domain.StatusPending {
		t.Fatalf("expected recovered pending state, got %#v", detail)
	}
}

func TestReadinessReflectsMySQLFailureAndRecovery(t *testing.T) {
	mysqlDown := true
	svc := runtimeapp.NewRuntimeStatusService(config.Config{ServiceName: "gonotify", HTTPAddr: ":8080", Version: "test"}, func(context.Context) error {
		if mysqlDown {
			return errors.New("mysql unavailable")
		}
		return nil
	})
	ready, checks := svc.Ready(context.Background())
	if ready || checks["database"] != "failed" {
		t.Fatalf("expected readiness failure while MySQL is down, ready=%t checks=%#v", ready, checks)
	}
	mysqlDown = false
	ready, checks = svc.Ready(context.Background())
	if !ready || checks["database"] != "ok" {
		t.Fatalf("expected readiness recovery, ready=%t checks=%#v", ready, checks)
	}
}

func BenchmarkBatchCreatePressureBaseline(b *testing.B) {
	repo := repository.NewMemoryTaskRepository()
	svc := service.NewTaskService(repo, service.NewRandomIDGenerator("task_bench"), service.NewRandomIDGenerator("outbox_bench"), service.NewRandomIDGenerator("delivery_bench"))
	ctx := context.Background()
	b.ReportAllocs()
	for n := 0; n < b.N; n++ {
		items := make([]service.BatchCreateWebhookItemInput, 0, 20)
		for i := 0; i < 20; i++ {
			items = append(items, service.BatchCreateWebhookItemInput{ClientID: fmt.Sprintf("%d-%d", n, i), TargetURL: "https://example.com/bench", Payload: map[string]any{"n": n, "i": i}, DedupeKey: fmt.Sprintf("bench-%d-%d", n, i)})
		}
		if _, err := svc.BatchCreateWebhook(ctx, service.BatchCreateWebhookInput{Items: items}); err != nil {
			b.Fatalf("BatchCreateWebhook() error = %v", err)
		}
	}
}

func ctxWithNoDeadline() context.Context { return context.Background() }
