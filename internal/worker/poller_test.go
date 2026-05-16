package worker

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"gonotify/internal/domain"
	"gonotify/internal/pressure"
)

type fakeRepository struct {
	mu             sync.Mutex
	jobs           []domain.DeliveryJob
	recovered      int
	recoverCalls   int
	claimed        int
	completeInputs []domain.CompleteDeliveryInput
	failInputs     []domain.FailDeliveryInput
}

func (r *fakeRepository) RecoverStaleDeliveries(_ context.Context, _, _ time.Time) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.recoverCalls++
	return r.recovered, nil
}
func (r *fakeRepository) ClaimDeliveries(_ context.Context, _ string, limit int, _ time.Time) ([]domain.DeliveryJob, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.claimed++
	if len(r.jobs) == 0 {
		return nil, nil
	}
	jobs := r.jobs
	if len(jobs) > limit {
		jobs = jobs[:limit]
	}
	return jobs, nil
}
func (r *fakeRepository) CompleteDelivery(_ context.Context, input domain.CompleteDeliveryInput) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.completeInputs = append(r.completeInputs, input)
	return nil
}
func (r *fakeRepository) FailDelivery(_ context.Context, input domain.FailDeliveryInput) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.failInputs = append(r.failInputs, input)
	return nil
}

type fakeDispatcher struct {
	err        error
	statusCode int
	dispatched []string
	mu         sync.Mutex
	inFlight   int
	maxFlight  int
	delay      time.Duration
}

func (d *fakeDispatcher) Dispatch(ctx context.Context, job domain.DeliveryJob) (int, error) {
	d.mu.Lock()
	d.inFlight++
	if d.inFlight > d.maxFlight {
		d.maxFlight = d.inFlight
	}
	d.dispatched = append(d.dispatched, job.Delivery.ID)
	d.mu.Unlock()
	if d.delay > 0 {
		select {
		case <-ctx.Done():
		case <-time.After(d.delay):
		}
	}
	d.mu.Lock()
	d.inFlight--
	d.mu.Unlock()
	return d.statusCode, d.err
}

func TestOutboxPollerRunOnceCompletesSuccessfulDelivery(t *testing.T) {
	repo := &fakeRepository{jobs: []domain.DeliveryJob{{Task: domain.WebhookTask{ID: "task-1"}, Outbox: domain.OutboxEvent{ID: "outbox-1"}, Delivery: domain.Delivery{ID: "delivery-1", AttemptCount: 1, MaxAttempts: 4}, Attempt: domain.DeliveryAttempt{ID: 10, AttemptNumber: 1}}}}
	dispatcher := &fakeDispatcher{statusCode: 204}
	poller := NewOutboxPoller(repo, dispatcher, PollerConfig{WorkerID: "worker-1", BatchSize: 1})
	if err := poller.RunOnce(context.Background()); err != nil {
		t.Fatalf("RunOnce() error = %v", err)
	}
	if len(dispatcher.dispatched) != 1 || dispatcher.dispatched[0] != "delivery-1" {
		t.Fatalf("expected delivery dispatched once, got %#v", dispatcher.dispatched)
	}
	if len(repo.completeInputs) != 1 || repo.completeInputs[0].DeliveryID != "delivery-1" {
		t.Fatalf("expected completed delivery recorded, got %#v", repo.completeInputs)
	}
	if repo.completeInputs[0].HTTPStatus != 204 {
		t.Fatalf("expected persisted http status 204, got %#v", repo.completeInputs[0].HTTPStatus)
	}
	if len(repo.failInputs) != 0 {
		t.Fatalf("expected no failed deliveries, got %#v", repo.failInputs)
	}
	if repo.recoverCalls == 0 {
		t.Fatal("expected recovery pass before claim")
	}
}

func TestOutboxPollerRunOnceMarksHeartbeat(t *testing.T) {
	repo := &fakeRepository{}
	dispatcher := &fakeDispatcher{statusCode: 204}
	heartbeats := 0
	poller := NewOutboxPoller(repo, dispatcher, PollerConfig{WorkerID: "worker-1", BatchSize: 1, Heartbeat: func() { heartbeats++ }})
	if err := poller.RunOnce(context.Background()); err != nil {
		t.Fatalf("RunOnce() error = %v", err)
	}
	if heartbeats != 1 {
		t.Fatalf("expected one heartbeat after successful poll iteration, got %d", heartbeats)
	}
}

func TestOutboxPollerRunOnceSchedulesRetryableFailure(t *testing.T) {
	repo := &fakeRepository{jobs: []domain.DeliveryJob{{Task: domain.WebhookTask{ID: "task-2"}, Outbox: domain.OutboxEvent{ID: "outbox-2"}, Delivery: domain.Delivery{ID: "delivery-2", AttemptCount: 1, MaxAttempts: 3}, Attempt: domain.DeliveryAttempt{ID: 11, AttemptNumber: 1}}}}
	dispatcher := &fakeDispatcher{err: &DispatchError{StatusCode: 503, Message: "unavailable", Retryable: true}}
	poller := NewOutboxPoller(repo, dispatcher, PollerConfig{WorkerID: "worker-1", BatchSize: 1, RetryBaseInterval: time.Second, RetryMaxInterval: 8 * time.Second})
	poller.now = func() time.Time { return time.Date(2026, 5, 15, 0, 0, 0, 0, time.UTC) }
	if err := poller.RunOnce(context.Background()); err != nil {
		t.Fatalf("RunOnce() error = %v", err)
	}
	if len(repo.failInputs) != 1 {
		t.Fatalf("expected one fail input, got %#v", repo.failInputs)
	}
	if !repo.failInputs[0].ShouldRetry {
		t.Fatalf("expected retry scheduling, got %#v", repo.failInputs[0])
	}
	if repo.failInputs[0].FailureClass != domain.FailureClassRetryable {
		t.Fatalf("expected retryable failure class, got %#v", repo.failInputs[0].FailureClass)
	}
}

func TestOutboxPollerRunOnceMovesTerminalFailureToDeadLetter(t *testing.T) {
	repo := &fakeRepository{jobs: []domain.DeliveryJob{{Task: domain.WebhookTask{ID: "task-3"}, Outbox: domain.OutboxEvent{ID: "outbox-3"}, Delivery: domain.Delivery{ID: "delivery-3", AttemptCount: 3, MaxAttempts: 3}, Attempt: domain.DeliveryAttempt{ID: 12, AttemptNumber: 3}}}}
	dispatcher := &fakeDispatcher{err: errors.New("network down")}
	poller := NewOutboxPoller(repo, dispatcher, PollerConfig{WorkerID: "worker-1", BatchSize: 1})
	if err := poller.RunOnce(context.Background()); err != nil {
		t.Fatalf("RunOnce() error = %v", err)
	}
	if len(repo.failInputs) != 1 || repo.failInputs[0].ShouldRetry {
		t.Fatalf("expected dead-letter failure, got %#v", repo.failInputs)
	}
}

func TestOutboxPollerRunsWorkerPoolConcurrently(t *testing.T) {
	jobs := make([]domain.DeliveryJob, 0, 4)
	for i := 0; i < 4; i++ {
		jobs = append(jobs, domain.DeliveryJob{
			Task:     domain.WebhookTask{ID: "task"},
			Outbox:   domain.OutboxEvent{ID: "outbox"},
			Delivery: domain.Delivery{ID: "delivery", AttemptCount: 1, MaxAttempts: 4},
			Attempt:  domain.DeliveryAttempt{ID: int64(i + 1), AttemptNumber: 1},
		})
	}
	repo := &fakeRepository{jobs: jobs}
	dispatcher := &fakeDispatcher{statusCode: 202, delay: 20 * time.Millisecond}
	poller := NewOutboxPoller(repo, dispatcher, PollerConfig{WorkerID: "worker-1", BatchSize: 4, WorkerConcurrency: 2})
	if err := poller.RunOnce(context.Background()); err != nil {
		t.Fatalf("RunOnce() error = %v", err)
	}
	if len(repo.completeInputs) != 4 {
		t.Fatalf("expected 4 completed deliveries, got %d", len(repo.completeInputs))
	}
	if dispatcher.maxFlight < 2 {
		t.Fatalf("expected concurrent dispatch, max in flight = %d", dispatcher.maxFlight)
	}
}

type denyingGuard struct{}

func (denyingGuard) Allow(context.Context, string, int, time.Duration) (pressure.Decision, error) {
	return pressure.Decision{Allowed: true}, nil
}
func (denyingGuard) Reserve(context.Context, string, time.Duration) (bool, error) { return true, nil }
func (denyingGuard) Acquire(context.Context, string, int, time.Duration) (pressure.ReleaseFunc, pressure.Decision, error) {
	return nil, pressure.Decision{Allowed: false, Reason: "concurrency_limited"}, nil
}
func (denyingGuard) Diagnostics() map[string]any { return map[string]any{"kind": "denying"} }

func TestOutboxPollerDefersDeliveryWhenPressureGuardBlocks(t *testing.T) {
	repo := &fakeRepository{jobs: []domain.DeliveryJob{{Task: domain.WebhookTask{ID: "task-pressure", TargetURL: "https://example.com/callback"}, Outbox: domain.OutboxEvent{ID: "outbox-pressure"}, Delivery: domain.Delivery{ID: "delivery-pressure", AttemptCount: 1, MaxAttempts: 4}, Attempt: domain.DeliveryAttempt{ID: 51, AttemptNumber: 1}}}}
	dispatcher := &fakeDispatcher{statusCode: 202}
	poller := NewOutboxPollerWithGuard(repo, dispatcher, PollerConfig{WorkerID: "worker-1", BatchSize: 1, WorkerConcurrency: 1, GlobalConcurrency: 1, RetryBaseInterval: time.Second}, denyingGuard{})
	if err := poller.RunOnce(context.Background()); err != nil {
		t.Fatalf("RunOnce() error = %v", err)
	}
	if len(dispatcher.dispatched) != 0 {
		t.Fatalf("expected pressure guard to prevent dispatch, got %#v", dispatcher.dispatched)
	}
	if len(repo.failInputs) != 1 || repo.failInputs[0].FailureClass != domain.FailureClassPressure || !repo.failInputs[0].ShouldRetry {
		t.Fatalf("expected retryable pressure failure, got %#v", repo.failInputs)
	}
}
