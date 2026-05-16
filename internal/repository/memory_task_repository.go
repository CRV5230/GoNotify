package repository

import (
	"context"
	"sort"
	"sync"
	"time"

	"gonotify/internal/domain"
)

type MemoryTaskRepository struct {
	mu       sync.RWMutex
	apps     map[string]domain.App
	appKeys  map[string]domain.AppKey
	keyHash  map[string]string
	tasks    map[string]domain.WebhookTask
	outbox   map[string]domain.OutboxEvent
	deliver  map[string]domain.Delivery
	attempts map[string][]domain.DeliveryAttempt
	dedupe   map[string]string
	audits   map[string]domain.AuditLog
	nextID   int64
}

func NewMemoryTaskRepository() *MemoryTaskRepository {
	repo := &MemoryTaskRepository{
		apps:     make(map[string]domain.App),
		appKeys:  make(map[string]domain.AppKey),
		keyHash:  make(map[string]string),
		tasks:    make(map[string]domain.WebhookTask),
		outbox:   make(map[string]domain.OutboxEvent),
		deliver:  make(map[string]domain.Delivery),
		attempts: make(map[string][]domain.DeliveryAttempt),
		dedupe:   make(map[string]string),
		audits:   make(map[string]domain.AuditLog),
		nextID:   1,
	}
	now := time.Now().UTC()
	repo.apps[domain.DefaultAppID] = domain.App{ID: domain.DefaultAppID, Name: domain.DefaultAppName, Status: domain.AppStatusActive, CreatedAt: now, UpdatedAt: now}
	return repo
}

func (r *MemoryTaskRepository) EnsureApp(_ context.Context, app domain.App) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	app = normalizeApp(app)
	r.apps[app.ID] = app
	return nil
}

func (r *MemoryTaskRepository) CreateApp(_ context.Context, app domain.App) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	app = normalizeApp(app)
	r.apps[app.ID] = app
	return nil
}

func (r *MemoryTaskRepository) GetApp(_ context.Context, id string) (domain.App, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	app, ok := r.apps[id]
	if !ok {
		return domain.App{}, ErrAppNotFound
	}
	return cloneApp(app), nil
}

func (r *MemoryTaskRepository) ListApps(_ context.Context, limit int) ([]domain.App, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if limit <= 0 {
		limit = 50
	}
	ids := make([]string, 0, len(r.apps))
	for id := range r.apps {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return r.apps[ids[i]].CreatedAt.After(r.apps[ids[j]].CreatedAt) })
	if len(ids) > limit {
		ids = ids[:limit]
	}
	out := make([]domain.App, 0, len(ids))
	for _, id := range ids {
		out = append(out, cloneApp(r.apps[id]))
	}
	return out, nil
}

func (r *MemoryTaskRepository) SetAppStatus(_ context.Context, id, status string, updatedAt time.Time) (domain.App, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	app, ok := r.apps[id]
	if !ok {
		return domain.App{}, ErrAppNotFound
	}
	app.Status = status
	app.UpdatedAt = updatedAt
	if status == domain.AppStatusDisabled {
		app.DisabledAt = ptrTime(updatedAt)
	} else {
		app.DisabledAt = nil
	}
	r.apps[id] = app
	return cloneApp(app), nil
}

func (r *MemoryTaskRepository) CreateAppKey(_ context.Context, key domain.AppKey) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.apps[key.AppID]; !ok {
		return ErrAppNotFound
	}
	if key.Status == "" {
		key.Status = domain.AppKeyStatusActive
	}
	r.appKeys[key.ID] = cloneAppKey(key)
	r.keyHash[key.TokenHash] = key.ID
	return nil
}

func (r *MemoryTaskRepository) RotateAppKey(_ context.Context, key domain.AppKey, rotatedAt time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.apps[key.AppID]; !ok {
		return ErrAppNotFound
	}
	if key.Status == "" {
		key.Status = domain.AppKeyStatusActive
	}
	r.appKeys[key.ID] = cloneAppKey(key)
	r.keyHash[key.TokenHash] = key.ID
	for id, existing := range r.appKeys {
		if existing.AppID == key.AppID && existing.ID != key.ID && existing.Status == domain.AppKeyStatusActive {
			existing.Status = domain.AppKeyStatusDisabled
			existing.DisabledAt = ptrTime(rotatedAt)
			existing.UpdatedAt = rotatedAt
			r.appKeys[id] = existing
		}
	}
	return nil
}

func (r *MemoryTaskRepository) GetAppKeyByHash(_ context.Context, tokenHash string) (domain.AppKey, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	id, ok := r.keyHash[tokenHash]
	if !ok {
		return domain.AppKey{}, ErrAppKeyNotFound
	}
	key, ok := r.appKeys[id]
	if !ok {
		return domain.AppKey{}, ErrAppKeyNotFound
	}
	return cloneAppKey(key), nil
}

func (r *MemoryTaskRepository) ListAppKeys(_ context.Context, appID string) ([]domain.AppKey, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if _, ok := r.apps[appID]; !ok {
		return nil, ErrAppNotFound
	}
	keys := make([]domain.AppKey, 0)
	for _, key := range r.appKeys {
		if key.AppID == appID {
			keys = append(keys, cloneAppKey(key))
		}
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i].CreatedAt.After(keys[j].CreatedAt) })
	return keys, nil
}

func (r *MemoryTaskRepository) DisableAppKey(_ context.Context, id string, disabledAt time.Time) (domain.AppKey, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	key, ok := r.appKeys[id]
	if !ok {
		return domain.AppKey{}, ErrAppKeyNotFound
	}
	key.Status = domain.AppKeyStatusDisabled
	key.DisabledAt = ptrTime(disabledAt)
	key.UpdatedAt = disabledAt
	r.appKeys[id] = key
	return cloneAppKey(key), nil
}

func (r *MemoryTaskRepository) DisableActiveAppKeys(_ context.Context, appID string, disabledAt time.Time) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.apps[appID]; !ok {
		return 0, ErrAppNotFound
	}
	count := 0
	for id, key := range r.appKeys {
		if key.AppID == appID && key.Status == domain.AppKeyStatusActive {
			key.Status = domain.AppKeyStatusDisabled
			key.DisabledAt = ptrTime(disabledAt)
			key.UpdatedAt = disabledAt
			r.appKeys[id] = key
			count++
		}
	}
	return count, nil
}

func (r *MemoryTaskRepository) TouchAppKey(_ context.Context, id string, usedAt time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	key, ok := r.appKeys[id]
	if !ok {
		return ErrAppKeyNotFound
	}
	key.LastUsedAt = ptrTime(usedAt)
	key.UpdatedAt = usedAt
	r.appKeys[id] = key
	return nil
}

func (r *MemoryTaskRepository) Create(_ context.Context, task domain.WebhookTask, outbox domain.OutboxEvent, delivery domain.Delivery) error {
	_, _, err := r.CreateIdempotent(context.Background(), task, outbox, delivery)
	return err
}

func (r *MemoryTaskRepository) CreateIdempotent(_ context.Context, task domain.WebhookTask, outbox domain.OutboxEvent, delivery domain.Delivery) (domain.WebhookTask, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if task.AppID != "" {
		if _, ok := r.apps[task.AppID]; !ok {
			return domain.WebhookTask{}, false, ErrAppNotFound
		}
	}
	if task.DedupeKey != "" {
		key := dedupeMapKey(task.AppID, task.DedupeKey)
		if existingID, ok := r.dedupe[key]; ok {
			return cloneTask(r.tasks[existingID]), true, nil
		}
		r.dedupe[key] = task.ID
	}
	r.tasks[task.ID] = cloneTask(task)
	r.outbox[outbox.ID] = cloneOutbox(outbox)
	r.deliver[delivery.ID] = cloneDelivery(delivery)
	return cloneTask(task), false, nil
}

func (r *MemoryTaskRepository) GetByID(_ context.Context, id string) (domain.WebhookTask, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	task, ok := r.tasks[id]
	if !ok {
		return domain.WebhookTask{}, ErrTaskNotFound
	}
	return cloneTask(task), nil
}

func (r *MemoryTaskRepository) FindByDedupeKey(_ context.Context, appID, dedupeKey string) (domain.WebhookTask, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	existingID, ok := r.dedupe[dedupeMapKey(appID, dedupeKey)]
	if !ok {
		return domain.WebhookTask{}, ErrTaskNotFound
	}
	task, ok := r.tasks[existingID]
	if !ok {
		return domain.WebhookTask{}, ErrTaskNotFound
	}
	return cloneTask(task), nil
}

func (r *MemoryTaskRepository) ListByApp(_ context.Context, filter domain.TaskFilter) ([]domain.WebhookTask, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if filter.Limit <= 0 {
		filter.Limit = 50
	}
	ids := make([]string, 0, len(r.tasks))
	for id, task := range r.tasks {
		if filter.AppID != "" && task.AppID != filter.AppID {
			continue
		}
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return r.tasks[ids[i]].CreatedAt.After(r.tasks[ids[j]].CreatedAt) })
	if len(ids) > filter.Limit {
		ids = ids[:filter.Limit]
	}
	out := make([]domain.WebhookTask, 0, len(ids))
	for _, id := range ids {
		out = append(out, cloneTask(r.tasks[id]))
	}
	return out, nil
}

func (r *MemoryTaskRepository) GetOutboxByID(_ context.Context, id string) (domain.OutboxEvent, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	outbox, ok := r.outbox[id]
	if !ok {
		return domain.OutboxEvent{}, ErrOutboxNotFound
	}
	return cloneOutbox(outbox), nil
}

func (r *MemoryTaskRepository) GetDeliveryByID(_ context.Context, id string) (domain.Delivery, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	delivery, ok := r.deliver[id]
	if !ok {
		return domain.Delivery{}, ErrDeliveryNotFound
	}
	return cloneDelivery(delivery), nil
}

func (r *MemoryTaskRepository) RecoverStaleDeliveries(_ context.Context, staleBefore, now time.Time) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	count := 0
	for id, delivery := range r.deliver {
		switch delivery.State {
		case domain.DeliveryStateProcessing:
			if delivery.ClaimedAt != nil && !delivery.ClaimedAt.After(staleBefore) {
				if task, ok := r.tasks[delivery.TaskID]; ok {
					task.Status = domain.StatusPending
					task.UpdatedAt = now
					task.LastError = domain.FailureClassRecovered
					r.tasks[task.ID] = task
				}
				if outbox, ok := r.outbox[delivery.OutboxID]; ok {
					outbox.Status = domain.OutboxStatusPending
					outbox.UpdatedAt = now
					outbox.LastError = domain.FailureClassRecovered
					outbox.ProcessingStartedAt = nil
					r.outbox[outbox.ID] = outbox
				}
				attempts := r.attempts[delivery.ID]
				if idx := findProcessingAttemptIndex(attempts, delivery.AttemptCount); idx >= 0 {
					attempts[idx].State = domain.AttemptStateRecovered
					attempts[idx].FailureClass = domain.FailureClassRecovered
					attempts[idx].ErrorMessage = "recovered after stale claim timeout"
					attempts[idx].FinishedAt = ptrTime(now)
					attempts[idx].UpdatedAt = now
					r.attempts[delivery.ID] = attempts
				}
				delivery.State = domain.DeliveryStatePending
				delivery.ClaimedBy = ""
				delivery.ClaimedAt = nil
				delivery.UpdatedAt = now
				delivery.LastError = ""
				delivery.LastFailureClass = ""
				r.deliver[id] = delivery
				count++
			}
		case domain.DeliveryStateRetryWait:
			if !delivery.NextAttemptAt.After(now) {
				delivery.State = domain.DeliveryStatePending
				delivery.UpdatedAt = now
				r.deliver[id] = delivery
				count++
			}
		}
	}
	return count, nil
}

func (r *MemoryTaskRepository) ClaimDeliveries(_ context.Context, workerID string, limit int, now time.Time) ([]domain.DeliveryJob, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if limit <= 0 {
		limit = 1
	}

	ids := make([]string, 0, len(r.deliver))
	for id, delivery := range r.deliver {
		if delivery.State == domain.DeliveryStatePending || (delivery.State == domain.DeliveryStateRetryWait && !delivery.NextAttemptAt.After(now)) {
			if app, ok := r.apps[delivery.AppID]; ok && app.Status == domain.AppStatusPaused {
				continue
			}
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool {
		left := r.deliver[ids[i]]
		right := r.deliver[ids[j]]
		if left.NextAttemptAt.Equal(right.NextAttemptAt) {
			return left.CreatedAt.Before(right.CreatedAt)
		}
		return left.NextAttemptAt.Before(right.NextAttemptAt)
	})

	jobs := make([]domain.DeliveryJob, 0, limit)
	for _, id := range ids {
		if len(jobs) >= limit {
			break
		}
		delivery := r.deliver[id]
		task, ok := r.tasks[delivery.TaskID]
		if !ok {
			continue
		}
		outbox, ok := r.outbox[delivery.OutboxID]
		if !ok {
			continue
		}

		delivery.State = domain.DeliveryStateProcessing
		delivery.AttemptCount++
		delivery.ClaimedBy = workerID
		delivery.ClaimedAt = ptrTime(now)
		delivery.LastAttemptAt = ptrTime(now)
		delivery.UpdatedAt = now
		delivery.LastError = ""
		r.deliver[id] = delivery

		task.Status = domain.StatusProcessing
		task.UpdatedAt = now
		task.LastError = ""
		r.tasks[task.ID] = task

		outbox.Status = domain.OutboxStatusProcessing
		outbox.ProcessingStartedAt = ptrTime(now)
		outbox.UpdatedAt = now
		outbox.LastError = ""
		r.outbox[outbox.ID] = outbox

		attempt := domain.DeliveryAttempt{
			ID:             r.nextAttemptID(),
			DeliveryID:     delivery.ID,
			TaskID:         delivery.TaskID,
			AttemptNumber:  delivery.AttemptCount,
			State:          domain.AttemptStateProcessing,
			IdempotencyKey: delivery.IdempotencyKey,
			StartedAt:      now,
			CreatedAt:      now,
			UpdatedAt:      now,
		}
		r.attempts[delivery.ID] = append(r.attempts[delivery.ID], attempt)
		jobs = append(jobs, domain.DeliveryJob{Task: cloneTask(task), Outbox: cloneOutbox(outbox), Delivery: cloneDelivery(delivery), Attempt: cloneAttempt(attempt)})
	}
	return jobs, nil
}

func (r *MemoryTaskRepository) CompleteDelivery(_ context.Context, input domain.CompleteDeliveryInput) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delivery, ok := r.deliver[input.DeliveryID]
	if !ok {
		return ErrDeliveryNotFound
	}
	if delivery.State != domain.DeliveryStateProcessing || (input.ClaimedBy != "" && delivery.ClaimedBy != input.ClaimedBy) {
		return ErrDeliveryConflict
	}
	task, ok := r.tasks[input.TaskID]
	if !ok {
		return ErrTaskNotFound
	}
	outbox, ok := r.outbox[input.OutboxID]
	if !ok {
		return ErrOutboxNotFound
	}
	attempts := r.attempts[input.DeliveryID]
	idx := findAttemptIndex(attempts, input.AttemptID)
	if idx < 0 || attempts[idx].State != domain.AttemptStateProcessing {
		return ErrDeliveryConflict
	}
	attempts[idx].State = domain.AttemptStateSucceeded
	attempts[idx].HTTPStatus = input.HTTPStatus
	attempts[idx].FinishedAt = ptrTime(input.CompletedAt)
	attempts[idx].UpdatedAt = input.CompletedAt
	attempts[idx].ErrorMessage = ""
	attempts[idx].FailureClass = ""
	r.attempts[input.DeliveryID] = attempts

	delivery.State = domain.DeliveryStateSucceeded
	delivery.UpdatedAt = input.CompletedAt
	delivery.SucceededAt = ptrTime(input.CompletedAt)
	delivery.LastHTTPStatus = input.HTTPStatus
	delivery.LastError = ""
	delivery.LastFailureClass = ""
	delivery.ClaimedBy = ""
	delivery.ClaimedAt = nil
	r.deliver[input.DeliveryID] = delivery

	task.Status = domain.StatusSucceeded
	task.UpdatedAt = input.CompletedAt
	task.RetryCount = max(0, delivery.AttemptCount-1)
	task.LastError = ""
	r.tasks[input.TaskID] = task

	outbox.Status = domain.OutboxStatusCompleted
	outbox.UpdatedAt = input.CompletedAt
	outbox.CompletedAt = ptrTime(input.CompletedAt)
	outbox.LastError = ""
	r.outbox[input.OutboxID] = outbox
	return nil
}

func (r *MemoryTaskRepository) FailDelivery(_ context.Context, input domain.FailDeliveryInput) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delivery, ok := r.deliver[input.DeliveryID]
	if !ok {
		return ErrDeliveryNotFound
	}
	if delivery.State != domain.DeliveryStateProcessing || (input.ClaimedBy != "" && delivery.ClaimedBy != input.ClaimedBy) {
		return ErrDeliveryConflict
	}
	task, ok := r.tasks[input.TaskID]
	if !ok {
		return ErrTaskNotFound
	}
	outbox, ok := r.outbox[input.OutboxID]
	if !ok {
		return ErrOutboxNotFound
	}
	attempts := r.attempts[input.DeliveryID]
	idx := findAttemptIndex(attempts, input.AttemptID)
	if idx < 0 || attempts[idx].State != domain.AttemptStateProcessing {
		return ErrDeliveryConflict
	}
	attempts[idx].State = domain.AttemptStateFailed
	attempts[idx].HTTPStatus = input.HTTPStatus
	attempts[idx].FailureClass = input.FailureClass
	attempts[idx].ErrorMessage = input.ErrorMessage
	attempts[idx].FinishedAt = ptrTime(input.FailedAt)
	attempts[idx].UpdatedAt = input.FailedAt
	r.attempts[input.DeliveryID] = attempts

	delivery.UpdatedAt = input.FailedAt
	delivery.LastHTTPStatus = input.HTTPStatus
	delivery.LastError = input.ErrorMessage
	delivery.LastFailureClass = input.FailureClass
	delivery.ClaimedBy = ""
	delivery.ClaimedAt = nil
	task.RetryCount = delivery.AttemptCount
	task.UpdatedAt = input.FailedAt
	task.LastError = input.ErrorMessage
	outbox.UpdatedAt = input.FailedAt
	outbox.LastError = input.ErrorMessage

	if input.ShouldRetry {
		delivery.State = domain.DeliveryStateRetryWait
		delivery.NextAttemptAt = input.NextAttemptAt
		task.Status = domain.StatusPending
		outbox.Status = domain.OutboxStatusPending
		outbox.ProcessingStartedAt = nil
	} else {
		delivery.State = domain.DeliveryStateDeadLetter
		delivery.DeadLetteredAt = ptrTime(input.FailedAt)
		task.Status = domain.StatusDeadLetter
		outbox.Status = domain.OutboxStatusFailed
	}

	r.deliver[input.DeliveryID] = delivery
	r.tasks[input.TaskID] = task
	r.outbox[input.OutboxID] = outbox
	return nil
}

func (r *MemoryTaskRepository) ListDeliveries(_ context.Context, filter domain.DeliveryFilter) ([]domain.DeliverySummary, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if filter.Limit <= 0 {
		filter.Limit = 50
	}
	ids := make([]string, 0, len(r.deliver))
	for id, delivery := range r.deliver {
		if filter.AppID != "" && delivery.AppID != filter.AppID {
			continue
		}
		if filter.State != "" && delivery.State != filter.State {
			continue
		}
		if filter.TaskID != "" && delivery.TaskID != filter.TaskID {
			continue
		}
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return r.deliver[ids[i]].CreatedAt.After(r.deliver[ids[j]].CreatedAt) })
	if len(ids) > filter.Limit {
		ids = ids[:filter.Limit]
	}
	out := make([]domain.DeliverySummary, 0, len(ids))
	for _, id := range ids {
		delivery := cloneDelivery(r.deliver[id])
		task := r.tasks[delivery.TaskID]
		out = append(out, domain.DeliverySummary{Delivery: delivery, TargetURL: task.TargetURL, TaskStatus: task.Status})
	}
	return out, nil
}

func (r *MemoryTaskRepository) GetDelivery(_ context.Context, id string) (domain.DeliveryDetail, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	delivery, ok := r.deliver[id]
	if !ok {
		return domain.DeliveryDetail{}, ErrDeliveryNotFound
	}
	task, ok := r.tasks[delivery.TaskID]
	if !ok {
		return domain.DeliveryDetail{}, ErrTaskNotFound
	}
	outbox, ok := r.outbox[delivery.OutboxID]
	if !ok {
		return domain.DeliveryDetail{}, ErrOutboxNotFound
	}
	attempts := r.attempts[id]
	cloned := make([]domain.DeliveryAttempt, 0, len(attempts))
	for _, attempt := range attempts {
		cloned = append(cloned, cloneAttempt(attempt))
	}
	return domain.DeliveryDetail{Delivery: cloneDelivery(delivery), Task: cloneTask(task), Outbox: cloneOutbox(outbox), Attempts: cloned}, nil
}

func (r *MemoryTaskRepository) RetryDelivery(_ context.Context, id string, requestedAt time.Time) (domain.Delivery, error) {
	return r.resetDeliveryState(id, requestedAt, false)
}

func (r *MemoryTaskRepository) ReplayDelivery(_ context.Context, id string, requestedAt time.Time) (domain.Delivery, error) {
	return r.resetDeliveryState(id, requestedAt, true)
}

func (r *MemoryTaskRepository) CancelDelivery(_ context.Context, id string, requestedAt time.Time) (domain.Delivery, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delivery, ok := r.deliver[id]
	if !ok {
		return domain.Delivery{}, ErrDeliveryNotFound
	}
	if delivery.State == domain.DeliveryStateProcessing || delivery.State == domain.DeliveryStateSucceeded {
		return domain.Delivery{}, ErrDeliveryConflict
	}
	task, ok := r.tasks[delivery.TaskID]
	if !ok {
		return domain.Delivery{}, ErrTaskNotFound
	}
	outbox, ok := r.outbox[delivery.OutboxID]
	if !ok {
		return domain.Delivery{}, ErrOutboxNotFound
	}
	delivery.State = domain.DeliveryStateCancelled
	delivery.UpdatedAt = requestedAt
	delivery.LastError = domain.FailureClassCancelled
	delivery.LastFailureClass = domain.FailureClassCancelled
	delivery.ClaimedBy = ""
	delivery.ClaimedAt = nil
	r.deliver[id] = delivery
	task.Status = domain.StatusCancelled
	task.UpdatedAt = requestedAt
	task.LastError = domain.FailureClassCancelled
	r.tasks[task.ID] = task
	outbox.Status = domain.OutboxStatusCancelled
	outbox.UpdatedAt = requestedAt
	outbox.LastError = domain.FailureClassCancelled
	outbox.ProcessingStartedAt = nil
	r.outbox[outbox.ID] = outbox
	return cloneDelivery(delivery), nil
}

func (r *MemoryTaskRepository) ReplayDeadLetters(_ context.Context, input domain.ReplayDeadLettersInput) (domain.ReplayDeadLettersResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if input.Limit <= 0 {
		input.Limit = 50
	}
	ids := make([]string, 0, len(r.deliver))
	for id, delivery := range r.deliver {
		if delivery.State != domain.DeliveryStateDeadLetter {
			continue
		}
		if input.AppID != "" && delivery.AppID != input.AppID {
			continue
		}
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return r.deliver[ids[i]].UpdatedAt.Before(r.deliver[ids[j]].UpdatedAt) })
	if len(ids) > input.Limit {
		ids = ids[:input.Limit]
	}
	result := domain.ReplayDeadLettersResult{Items: make([]domain.ReplayDeadLetterItemResult, 0, len(ids))}
	for _, id := range ids {
		delivery := r.deliver[id]
		task := r.tasks[delivery.TaskID]
		outbox := r.outbox[delivery.OutboxID]
		delivery.State = domain.DeliveryStatePending
		delivery.NextAttemptAt = input.RequestedAt
		delivery.UpdatedAt = input.RequestedAt
		delivery.DeadLetteredAt = nil
		delivery.LastError = ""
		delivery.LastFailureClass = ""
		delivery.ClaimedBy = ""
		delivery.ClaimedAt = nil
		delivery.AttemptCount = 0
		r.deliver[id] = delivery
		task.Status = domain.StatusPending
		task.RetryCount = 0
		task.LastError = ""
		task.UpdatedAt = input.RequestedAt
		r.tasks[task.ID] = task
		outbox.Status = domain.OutboxStatusPending
		outbox.LastError = ""
		outbox.ProcessingStartedAt = nil
		outbox.UpdatedAt = input.RequestedAt
		r.outbox[outbox.ID] = outbox
		cloned := cloneDelivery(delivery)
		result.Items = append(result.Items, domain.ReplayDeadLetterItemResult{DeliveryID: delivery.ID, TaskID: delivery.TaskID, Status: domain.ReplayItemReplayed, Delivery: &cloned})
		result.Replayed++
	}
	return result, nil
}

func (r *MemoryTaskRepository) Cleanup(_ context.Context, input domain.CleanupInput) (domain.CleanupResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if input.Limit <= 0 {
		input.Limit = 100
	}
	ids := make([]string, 0, len(r.deliver))
	for id, delivery := range r.deliver {
		if !isTerminalDeliveryState(delivery.State) {
			continue
		}
		if delivery.UpdatedAt.Before(input.Cutoff) {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return r.deliver[ids[i]].UpdatedAt.Before(r.deliver[ids[j]].UpdatedAt) })
	if len(ids) > input.Limit {
		ids = ids[:input.Limit]
	}
	result := domain.CleanupResult{DryRun: input.DryRun, Cutoff: input.Cutoff, Limit: input.Limit, TerminalCandidates: len(ids), Deliveries: len(ids), OutboxEvents: len(ids), Tasks: len(ids)}
	for _, id := range ids {
		result.Attempts += len(r.attempts[id])
	}
	if input.DryRun {
		return result, nil
	}
	for _, id := range ids {
		delivery := r.deliver[id]
		task := r.tasks[delivery.TaskID]
		delete(r.attempts, id)
		delete(r.deliver, id)
		delete(r.outbox, delivery.OutboxID)
		delete(r.tasks, delivery.TaskID)
		if task.DedupeKey != "" {
			delete(r.dedupe, dedupeMapKey(task.AppID, task.DedupeKey))
		}
	}
	return result, nil
}

func (r *MemoryTaskRepository) RecordAuditLog(_ context.Context, log domain.AuditLog) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.audits[log.ID] = cloneAuditLog(log)
	return nil
}

func (r *MemoryTaskRepository) ListAuditLogs(_ context.Context, filter domain.AuditLogFilter) ([]domain.AuditLog, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if filter.Limit <= 0 {
		filter.Limit = 50
	}
	ids := make([]string, 0, len(r.audits))
	for id, log := range r.audits {
		if filter.AppID != "" && log.AppID != filter.AppID {
			continue
		}
		if filter.Action != "" && log.Action != filter.Action {
			continue
		}
		if filter.ResourceType != "" && log.ResourceType != filter.ResourceType {
			continue
		}
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return r.audits[ids[i]].CreatedAt.After(r.audits[ids[j]].CreatedAt) })
	if len(ids) > filter.Limit {
		ids = ids[:filter.Limit]
	}
	out := make([]domain.AuditLog, 0, len(ids))
	for _, id := range ids {
		out = append(out, cloneAuditLog(r.audits[id]))
	}
	return out, nil
}

func (r *MemoryTaskRepository) resetDeliveryState(id string, requestedAt time.Time, replay bool) (domain.Delivery, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delivery, ok := r.deliver[id]
	if !ok {
		return domain.Delivery{}, ErrDeliveryNotFound
	}
	if delivery.State == domain.DeliveryStateSucceeded {
		return domain.Delivery{}, ErrDeliveryDuplicateSuppressed
	}
	if delivery.State == domain.DeliveryStateProcessing || delivery.State == domain.DeliveryStateCancelled {
		return domain.Delivery{}, ErrDeliveryConflict
	}
	task := r.tasks[delivery.TaskID]
	outbox := r.outbox[delivery.OutboxID]
	delivery.State = domain.DeliveryStatePending
	delivery.NextAttemptAt = requestedAt
	delivery.UpdatedAt = requestedAt
	delivery.DeadLetteredAt = nil
	delivery.LastError = ""
	delivery.LastFailureClass = ""
	delivery.ClaimedBy = ""
	delivery.ClaimedAt = nil
	if replay {
		delivery.AttemptCount = 0
	}
	r.deliver[id] = delivery
	task.Status = domain.StatusPending
	task.UpdatedAt = requestedAt
	task.LastError = ""
	if replay {
		task.RetryCount = 0
	}
	r.tasks[task.ID] = task
	outbox.Status = domain.OutboxStatusPending
	outbox.UpdatedAt = requestedAt
	outbox.LastError = ""
	outbox.ProcessingStartedAt = nil
	r.outbox[outbox.ID] = outbox
	return cloneDelivery(delivery), nil
}

func (r *MemoryTaskRepository) nextAttemptID() int64 {
	id := r.nextID
	r.nextID++
	return id
}

func findAttemptIndex(attempts []domain.DeliveryAttempt, id int64) int {
	for i := range attempts {
		if attempts[i].ID == id {
			return i
		}
	}
	return -1
}

func findProcessingAttemptIndex(attempts []domain.DeliveryAttempt, attemptNumber int) int {
	for i := range attempts {
		if attempts[i].AttemptNumber == attemptNumber && attempts[i].State == domain.AttemptStateProcessing {
			return i
		}
	}
	return -1
}

func cloneTask(task domain.WebhookTask) domain.WebhookTask {
	task.Payload = cloneMap(task.Payload)
	return task
}

func normalizeApp(app domain.App) domain.App {
	if app.Status == "" {
		app.Status = domain.AppStatusActive
	}
	return app
}

func cloneApp(app domain.App) domain.App {
	app.DisabledAt = cloneTimePtr(app.DisabledAt)
	return app
}

func cloneAppKey(key domain.AppKey) domain.AppKey {
	key.LastUsedAt = cloneTimePtr(key.LastUsedAt)
	key.DisabledAt = cloneTimePtr(key.DisabledAt)
	return key
}

func cloneAuditLog(log domain.AuditLog) domain.AuditLog {
	log.Details = cloneMap(log.Details)
	return log
}

func isTerminalDeliveryState(state string) bool {
	return state == domain.DeliveryStateSucceeded || state == domain.DeliveryStateDeadLetter || state == domain.DeliveryStateCancelled
}

func dedupeMapKey(appID, dedupeKey string) string {
	return appID + "\x00" + dedupeKey
}

func cloneOutbox(outbox domain.OutboxEvent) domain.OutboxEvent {
	outbox.ProcessingStartedAt = cloneTimePtr(outbox.ProcessingStartedAt)
	outbox.CompletedAt = cloneTimePtr(outbox.CompletedAt)
	return outbox
}

func cloneDelivery(delivery domain.Delivery) domain.Delivery {
	delivery.ClaimedAt = cloneTimePtr(delivery.ClaimedAt)
	delivery.LastAttemptAt = cloneTimePtr(delivery.LastAttemptAt)
	delivery.SucceededAt = cloneTimePtr(delivery.SucceededAt)
	delivery.DeadLetteredAt = cloneTimePtr(delivery.DeadLetteredAt)
	return delivery
}

func cloneAttempt(attempt domain.DeliveryAttempt) domain.DeliveryAttempt {
	attempt.FinishedAt = cloneTimePtr(attempt.FinishedAt)
	return attempt
}

func cloneMap(input map[string]any) map[string]any {
	if input == nil {
		return nil
	}
	output := make(map[string]any, len(input))
	for key, value := range input {
		output[key] = cloneMapValue(value)
	}
	return output
}

func cloneMapValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		return cloneMap(typed)
	case []any:
		output := make([]any, len(typed))
		for i, item := range typed {
			output[i] = cloneMapValue(item)
		}
		return output
	default:
		return typed
	}
}

func ptrTime(value time.Time) *time.Time {
	cloned := value
	return &cloned
}

func cloneTimePtr(input *time.Time) *time.Time {
	if input == nil {
		return nil
	}
	return ptrTime(*input)
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}
