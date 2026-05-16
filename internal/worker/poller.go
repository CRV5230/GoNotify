package worker

import (
	"context"
	"errors"
	"log"
	"net/url"
	"strings"
	"sync"
	"time"

	"gonotify/internal/domain"
	"gonotify/internal/pressure"
)

type DeliveryRepository interface {
	RecoverStaleDeliveries(ctx context.Context, staleBefore, now time.Time) (int, error)
	ClaimDeliveries(ctx context.Context, workerID string, limit int, now time.Time) ([]domain.DeliveryJob, error)
	CompleteDelivery(ctx context.Context, input domain.CompleteDeliveryInput) error
	FailDelivery(ctx context.Context, input domain.FailDeliveryInput) error
}

type Dispatcher interface {
	Dispatch(ctx context.Context, job domain.DeliveryJob) (int, error)
}

type PollerConfig struct {
	WorkerID          string
	PollInterval      time.Duration
	BatchSize         int
	DeliveryTimeout   time.Duration
	RetryBaseInterval time.Duration
	RetryMaxInterval  time.Duration
	StaleClaimTimeout time.Duration
	WorkerConcurrency int
	GlobalConcurrency int
	TargetConcurrency int
	Heartbeat         func()
	ErrorHandler      func(error)
}

type OutboxPoller struct {
	repo       DeliveryRepository
	dispatcher Dispatcher
	cfg        PollerConfig
	guard      pressure.Guard
	now        func() time.Time
}

func NewOutboxPoller(repo DeliveryRepository, dispatcher Dispatcher, cfg PollerConfig) *OutboxPoller {
	return NewOutboxPollerWithGuard(repo, dispatcher, cfg, pressure.NoopGuard{})
}

func NewOutboxPollerWithGuard(repo DeliveryRepository, dispatcher Dispatcher, cfg PollerConfig, guard pressure.Guard) *OutboxPoller {
	if cfg.WorkerID == "" {
		cfg.WorkerID = "worker-main"
	}
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = time.Second
	}
	if cfg.BatchSize <= 0 {
		cfg.BatchSize = 1
	}
	if cfg.DeliveryTimeout <= 0 {
		cfg.DeliveryTimeout = 5 * time.Second
	}
	if cfg.RetryBaseInterval <= 0 {
		cfg.RetryBaseInterval = time.Second
	}
	if cfg.RetryMaxInterval <= 0 {
		cfg.RetryMaxInterval = 30 * time.Second
	}
	if cfg.StaleClaimTimeout <= 0 {
		cfg.StaleClaimTimeout = 30 * time.Second
	}
	if cfg.WorkerConcurrency <= 0 {
		cfg.WorkerConcurrency = 1
	}
	if guard == nil {
		guard = pressure.NoopGuard{}
	}
	return &OutboxPoller{repo: repo, dispatcher: dispatcher, cfg: cfg, guard: guard, now: func() time.Time { return time.Now().UTC() }}
}

func (p *OutboxPoller) Run(ctx context.Context) error {
	if err := p.RecoverOnce(ctx); err != nil {
		return err
	}
	ticker := time.NewTicker(p.cfg.PollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			if err := p.RunOnce(ctx); err != nil {
				log.Printf("delivery poller iteration failed: %v", err)
				p.markError(err)
			}
		}
	}
}

func (p *OutboxPoller) RecoverOnce(ctx context.Context) error {
	now := p.now()
	_, err := p.repo.RecoverStaleDeliveries(ctx, now.Add(-p.cfg.StaleClaimTimeout), now)
	return err
}

func (p *OutboxPoller) RunOnce(ctx context.Context) error {
	if err := p.RecoverOnce(ctx); err != nil {
		return err
	}
	now := p.now()
	jobs, err := p.repo.ClaimDeliveries(ctx, p.cfg.WorkerID, p.cfg.BatchSize, now)
	if err != nil {
		return err
	}
	if err := p.dispatchJobs(ctx, jobs); err != nil {
		return err
	}
	p.markHeartbeat()
	return nil
}

func (p *OutboxPoller) markHeartbeat() {
	if p.cfg.Heartbeat != nil {
		p.cfg.Heartbeat()
	}
}

func (p *OutboxPoller) markError(err error) {
	if p.cfg.ErrorHandler != nil {
		p.cfg.ErrorHandler(err)
	}
}

func (p *OutboxPoller) dispatchJobs(ctx context.Context, jobs []domain.DeliveryJob) error {
	if len(jobs) == 0 {
		return nil
	}
	workers := p.cfg.WorkerConcurrency
	if workers <= 1 || len(jobs) == 1 {
		for _, job := range jobs {
			if err := p.dispatchOne(ctx, job); err != nil {
				return err
			}
		}
		return nil
	}
	sem := make(chan struct{}, workers)
	errCh := make(chan error, len(jobs))
	var wg sync.WaitGroup
	for _, job := range jobs {
		job := job
		sem <- struct{}{}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			errCh <- p.dispatchOne(ctx, job)
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		if err != nil {
			return err
		}
	}
	return nil
}

func (p *OutboxPoller) dispatchOne(ctx context.Context, job domain.DeliveryJob) error {
	releases := make([]pressure.ReleaseFunc, 0, 2)
	defer func() {
		for i := len(releases) - 1; i >= 0; i-- {
			_ = releases[i](context.Background())
		}
	}()
	for _, gate := range []struct {
		key   string
		limit int
	}{
		{key: "global", limit: p.cfg.GlobalConcurrency},
		{key: "target:" + targetHost(job.Task.TargetURL), limit: p.cfg.TargetConcurrency},
	} {
		release, decision, err := p.guard.Acquire(ctx, gate.key, gate.limit, p.cfg.DeliveryTimeout+p.cfg.RetryBaseInterval)
		if err != nil {
			log.Printf("pressure guard degraded key=%s error=%v", gate.key, err)
		}
		if !decision.Allowed {
			return p.deferForPressure(ctx, job, decision.Reason)
		}
		if release != nil {
			releases = append(releases, release)
		}
	}
	dispatchCtx, cancel := context.WithTimeout(ctx, p.cfg.DeliveryTimeout)
	statusCode, err := p.dispatcher.Dispatch(dispatchCtx, job)
	cancel()
	finishedAt := p.now()
	if err != nil {
		failure := p.classifyFailure(job, err, finishedAt)
		if repoErr := p.repo.FailDelivery(ctx, failure); repoErr != nil {
			return repoErr
		}
		log.Printf("delivery failed delivery_id=%s task_id=%s attempt=%d retry=%t error=%q", job.Delivery.ID, job.Task.ID, job.Attempt.AttemptNumber, failure.ShouldRetry, failure.ErrorMessage)
		return nil
	}
	if err := p.repo.CompleteDelivery(ctx, domain.CompleteDeliveryInput{DeliveryID: job.Delivery.ID, AttemptID: job.Attempt.ID, OutboxID: job.Outbox.ID, TaskID: job.Task.ID, ClaimedBy: job.Delivery.ClaimedBy, CompletedAt: finishedAt, HTTPStatus: statusCode}); err != nil {
		return err
	}
	log.Printf("delivery completed delivery_id=%s task_id=%s attempt=%d", job.Delivery.ID, job.Task.ID, job.Attempt.AttemptNumber)
	return nil
}

func (p *OutboxPoller) deferForPressure(ctx context.Context, job domain.DeliveryJob, reason string) error {
	now := p.now()
	if reason == "" {
		reason = "pressure_guard"
	}
	failure := domain.FailDeliveryInput{
		DeliveryID:    job.Delivery.ID,
		AttemptID:     job.Attempt.ID,
		OutboxID:      job.Outbox.ID,
		TaskID:        job.Task.ID,
		ClaimedBy:     job.Delivery.ClaimedBy,
		FailedAt:      now,
		ErrorMessage:  "dispatch deferred by pressure guard: " + reason,
		FailureClass:  domain.FailureClassPressure,
		ShouldRetry:   job.Delivery.AttemptCount < job.Delivery.MaxAttempts,
		NextAttemptAt: now.Add(p.retryDelay(job.Delivery.AttemptCount)),
	}
	return p.repo.FailDelivery(ctx, failure)
}

func (p *OutboxPoller) classifyFailure(job domain.DeliveryJob, err error, failedAt time.Time) domain.FailDeliveryInput {
	failure := domain.FailDeliveryInput{DeliveryID: job.Delivery.ID, AttemptID: job.Attempt.ID, OutboxID: job.Outbox.ID, TaskID: job.Task.ID, ClaimedBy: job.Delivery.ClaimedBy, FailedAt: failedAt, ErrorMessage: err.Error(), FailureClass: domain.FailureClassTerminal}
	var dispatchErr *DispatchError
	if errors.As(err, &dispatchErr) {
		failure.HTTPStatus = dispatchErr.StatusCode
		if dispatchErr.Retryable {
			failure.FailureClass = domain.FailureClassRetryable
		}
	} else {
		failure.FailureClass = domain.FailureClassRetryable
	}
	if failure.FailureClass == domain.FailureClassRetryable && job.Delivery.AttemptCount < job.Delivery.MaxAttempts {
		failure.ShouldRetry = true
		failure.NextAttemptAt = failedAt.Add(p.retryDelay(job.Delivery.AttemptCount))
	}
	return failure
}

func targetHost(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" {
		return "unknown"
	}
	return strings.ToLower(parsed.Host)
}

func (p *OutboxPoller) retryDelay(attempt int) time.Duration {
	if attempt <= 1 {
		return p.cfg.RetryBaseInterval
	}
	delay := p.cfg.RetryBaseInterval
	for i := 1; i < attempt; i++ {
		delay *= 2
		if delay >= p.cfg.RetryMaxInterval {
			return p.cfg.RetryMaxInterval
		}
	}
	if delay > p.cfg.RetryMaxInterval {
		return p.cfg.RetryMaxInterval
	}
	return delay
}
