package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"gonotify/internal/domain"
	"gonotify/internal/pressure"
	"gonotify/internal/repository"
)

var ErrInvalidTargetURL = errors.New("invalid target_url")
var ErrTaskNotFound = errors.New("task not found")
var ErrDeliveryNotFound = errors.New("delivery not found")
var ErrDeliveryConflict = errors.New("delivery action conflict")
var ErrDeliveryDuplicateSuppressed = errors.New("delivery replay suppressed by idempotency contract")
var ErrBackpressure = errors.New("request rejected by pressure guard")
var ErrInvalidDedupeKey = errors.New("invalid dedupe_key")
var ErrInvalidMaxRetries = errors.New("invalid max_retries")

type IDGenerator func() (string, error)

type TaskService struct {
	repo                repository.TaskRepository
	taskIDGenerator     IDGenerator
	batchIDGenerator    IDGenerator
	outboxIDGenerator   IDGenerator
	deliveryIDGenerator IDGenerator
	defaultAppID        string
	targetPolicy        TargetPolicy
	guard               pressure.Guard
	guardConfig         PressureConfig
	maxRetriesLimit     int
	now                 func() time.Time
}

type CreateWebhookInput struct {
	AppID      string
	TargetURL  string
	Payload    map[string]any
	MaxRetries int
	DedupeKey  string
}

type BatchCreateWebhookInput struct {
	AppID string
	Items []BatchCreateWebhookItemInput
}

type BatchCreateWebhookItemInput struct {
	ClientID   string
	TargetURL  string
	Payload    map[string]any
	MaxRetries int
	DedupeKey  string
}

type BatchCreateWebhookResult struct {
	BatchID string                         `json:"batch_id"`
	Items   []BatchCreateWebhookItemResult `json:"items"`
}

type BatchCreateWebhookItemResult struct {
	Index     int    `json:"index"`
	ClientID  string `json:"client_id,omitempty"`
	Status    string `json:"status"`
	TaskID    string `json:"task_id,omitempty"`
	DedupeKey string `json:"dedupe_key,omitempty"`
	Error     string `json:"error,omitempty"`
}

type PressureConfig struct {
	IngressLimit         int
	HotKeyLimit          int
	Window               time.Duration
	DedupeReservationTTL time.Duration
}

func NewTaskService(repo repository.TaskRepository, taskIDGenerator, outboxIDGenerator, deliveryIDGenerator IDGenerator) *TaskService {
	return NewTaskServiceWithDefaultApp(repo, taskIDGenerator, outboxIDGenerator, deliveryIDGenerator, domain.DefaultAppID, NewTargetPolicy(TargetPolicyConfig{}))
}

func NewTaskServiceWithDefaultApp(repo repository.TaskRepository, taskIDGenerator, outboxIDGenerator, deliveryIDGenerator IDGenerator, defaultAppID string, targetPolicy TargetPolicy) *TaskService {
	if outboxIDGenerator == nil {
		outboxIDGenerator = taskIDGenerator
	}
	if deliveryIDGenerator == nil {
		deliveryIDGenerator = outboxIDGenerator
	}
	return &TaskService{
		repo:                repo,
		taskIDGenerator:     taskIDGenerator,
		batchIDGenerator:    NewRandomIDGenerator("batch"),
		outboxIDGenerator:   outboxIDGenerator,
		deliveryIDGenerator: deliveryIDGenerator,
		defaultAppID:        defaultAppID,
		targetPolicy:        targetPolicy,
		guard:               pressure.NoopGuard{},
		guardConfig:         defaultPressureConfig(),
		maxRetriesLimit:     10,
		now:                 time.Now().UTC,
	}
}

func (s *TaskService) WithBatchIDGenerator(generator IDGenerator) *TaskService {
	if generator != nil {
		s.batchIDGenerator = generator
	}
	return s
}

func (s *TaskService) WithMaxRetriesLimit(limit int) *TaskService {
	if limit > 0 {
		s.maxRetriesLimit = limit
	}
	return s
}

func (s *TaskService) WithPressureGuard(guard pressure.Guard, cfg PressureConfig) *TaskService {
	if guard == nil {
		guard = pressure.NoopGuard{}
	}
	s.guard = guard
	if cfg.Window <= 0 {
		cfg.Window = time.Second
	}
	if cfg.DedupeReservationTTL <= 0 {
		cfg.DedupeReservationTTL = time.Minute
	}
	s.guardConfig = cfg
	return s
}

func (s *TaskService) CreateWebhook(ctx context.Context, input CreateWebhookInput) (domain.WebhookTask, error) {
	task, _, err := s.createWebhook(ctx, input)
	return task, err
}

func (s *TaskService) BatchCreateWebhook(ctx context.Context, input BatchCreateWebhookInput) (BatchCreateWebhookResult, error) {
	batchID, err := s.batchIDGenerator()
	if err != nil {
		return BatchCreateWebhookResult{}, err
	}
	batch := BatchCreateWebhookResult{BatchID: batchID, Items: make([]BatchCreateWebhookItemResult, 0, len(input.Items))}
	for i, item := range input.Items {
		result := BatchCreateWebhookItemResult{Index: i, ClientID: item.ClientID, DedupeKey: normalizeDedupeKey(item.DedupeKey)}
		if item.Payload == nil {
			result.Status = "rejected"
			result.Error = "payload is required"
			batch.Items = append(batch.Items, result)
			continue
		}
		task, duplicate, err := s.createWebhook(ctx, CreateWebhookInput{AppID: input.AppID, TargetURL: item.TargetURL, Payload: item.Payload, MaxRetries: item.MaxRetries, DedupeKey: item.DedupeKey})
		if err != nil {
			result.Status = "rejected"
			result.Error = err.Error()
			batch.Items = append(batch.Items, result)
			continue
		}
		result.TaskID = task.ID
		if duplicate {
			result.Status = "duplicate"
		} else {
			result.Status = "created"
		}
		if result.DedupeKey == "" {
			result.DedupeKey = task.DedupeKey
		}
		batch.Items = append(batch.Items, result)
	}
	return batch, nil
}

func (s *TaskService) createWebhook(ctx context.Context, input CreateWebhookInput) (domain.WebhookTask, bool, error) {
	appID := normalizeAppID(input.AppID, s.defaultAppID)
	if err := s.targetPolicy.ValidateCreationTarget(input.TargetURL); err != nil {
		if errors.Is(err, ErrUnsafeTargetURL) {
			return domain.WebhookTask{}, false, ErrUnsafeTargetURL
		}
		return domain.WebhookTask{}, false, ErrInvalidTargetURL
	}
	dedupeKey := normalizeDedupeKey(input.DedupeKey)
	if len(dedupeKey) > 128 {
		return domain.WebhookTask{}, false, ErrInvalidDedupeKey
	}
	maxRetries, err := s.normalizeMaxRetries(input.MaxRetries)
	if err != nil {
		return domain.WebhookTask{}, false, err
	}
	if decision, err := s.guard.Allow(ctx, "ingress:"+appID, s.guardConfig.IngressLimit, s.guardConfig.Window); err == nil && !decision.Allowed {
		return domain.WebhookTask{}, false, fmt.Errorf("%w: %s", ErrBackpressure, decision.Reason)
	}
	hotKey := hotspotKey(appID, input.TargetURL, input.DedupeKey)
	if decision, err := s.guard.Allow(ctx, "hot:"+hotKey, s.guardConfig.HotKeyLimit, s.guardConfig.Window); err == nil && !decision.Allowed {
		return domain.WebhookTask{}, false, fmt.Errorf("%w: hotspot %s", ErrBackpressure, decision.Reason)
	}

	now := s.now()
	if dedupeKey != "" {
		if reserved, err := s.guard.Reserve(ctx, appID+":"+dedupeKey, s.guardConfig.DedupeReservationTTL); err == nil && !reserved {
			existing, duplicateErr := s.repo.FindByDedupeKey(ctx, appID, dedupeKey)
			if duplicateErr == nil {
				return existing, true, nil
			}
		}
	}
	taskID, err := s.taskIDGenerator()
	if err != nil {
		return domain.WebhookTask{}, false, err
	}
	outboxID, err := s.outboxIDGenerator()
	if err != nil {
		return domain.WebhookTask{}, false, err
	}
	deliveryID, err := s.deliveryIDGenerator()
	if err != nil {
		return domain.WebhookTask{}, false, err
	}
	task := domain.WebhookTask{
		ID:         taskID,
		AppID:      appID,
		TargetURL:  input.TargetURL,
		DedupeKey:  dedupeKey,
		Payload:    clonePayload(input.Payload),
		Status:     domain.StatusPending,
		MaxRetries: maxRetries,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	outbox := domain.OutboxEvent{
		ID:        outboxID,
		AppID:     task.AppID,
		TaskID:    task.ID,
		Topic:     domain.OutboxTopicWebhookDispatch,
		Status:    domain.OutboxStatusPending,
		CreatedAt: now,
		UpdatedAt: now,
	}
	delivery := domain.Delivery{
		ID:             deliveryID,
		AppID:          task.AppID,
		TaskID:         task.ID,
		OutboxID:       outbox.ID,
		ChannelType:    domain.ChannelTypeWebhook,
		State:          domain.DeliveryStatePending,
		IdempotencyKey: idempotencyKeyForTask(task),
		AttemptCount:   0,
		MaxAttempts:    task.MaxRetries + 1,
		NextAttemptAt:  now,
		CreatedAt:      now,
		UpdatedAt:      now,
	}

	created, duplicate, err := s.repo.CreateIdempotent(ctx, task, outbox, delivery)
	if err != nil {
		return domain.WebhookTask{}, false, err
	}

	return created, duplicate, nil
}

func (s *TaskService) GetWebhook(ctx context.Context, id string) (domain.WebhookTask, error) {
	task, err := s.repo.GetByID(ctx, id)
	if err != nil {
		if errors.Is(err, repository.ErrTaskNotFound) {
			return domain.WebhookTask{}, ErrTaskNotFound
		}
		return domain.WebhookTask{}, err
	}
	return task, nil
}

func (s *TaskService) ListWebhooksByApp(ctx context.Context, appID string, limit int) ([]domain.WebhookTask, error) {
	return s.repo.ListByApp(ctx, domain.TaskFilter{AppID: strings.TrimSpace(appID), Limit: limit})
}

func StaticIDGenerator(id string) IDGenerator {
	return func() (string, error) { return id, nil }
}

func SequenceIDGenerator(ids ...string) IDGenerator {
	index := 0
	return func() (string, error) {
		if index >= len(ids) {
			return ids[len(ids)-1], nil
		}
		value := ids[index]
		index++
		return value, nil
	}
}

func NewRandomIDGenerator(prefix string) IDGenerator {
	return func() (string, error) {
		buf := make([]byte, 8)
		if _, err := rand.Read(buf); err != nil {
			return "", err
		}
		return prefix + "_" + hex.EncodeToString(buf), nil
	}
}

func (s *TaskService) normalizeMaxRetries(value int) (int, error) {
	if value <= 0 {
		defaultRetries := 3
		if s.maxRetriesLimit > 0 && defaultRetries > s.maxRetriesLimit {
			return s.maxRetriesLimit, nil
		}
		return defaultRetries, nil
	}
	if s.maxRetriesLimit > 0 && value > s.maxRetriesLimit {
		return 0, ErrInvalidMaxRetries
	}
	return value, nil
}

func defaultPressureConfig() PressureConfig {
	return PressureConfig{IngressLimit: 0, HotKeyLimit: 0, Window: time.Second, DedupeReservationTTL: time.Minute}
}

func normalizeDedupeKey(value string) string {
	return strings.TrimSpace(value)
}

func idempotencyKeyForTask(task domain.WebhookTask) string {
	if task.DedupeKey != "" {
		return task.AppID + ":" + task.DedupeKey
	}
	return task.ID
}

func normalizeAppID(input, fallback string) string {
	input = strings.TrimSpace(input)
	if input == "" {
		return fallback
	}
	return input
}

func hotspotKey(appID, targetURL, dedupeKey string) string {
	if key := normalizeDedupeKey(dedupeKey); key != "" {
		return appID + ":dedupe:" + key
	}
	parsed, err := url.Parse(targetURL)
	if err != nil || parsed.Host == "" {
		return appID + ":invalid-target"
	}
	return appID + ":target:" + strings.ToLower(parsed.Host)
}

func clonePayload(input map[string]any) map[string]any {
	if input == nil {
		return map[string]any{}
	}
	output := make(map[string]any, len(input))
	for key, value := range input {
		output[key] = clonePayloadValue(value)
	}
	return output
}

func clonePayloadValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		return clonePayload(typed)
	case []any:
		output := make([]any, len(typed))
		for i, item := range typed {
			output[i] = clonePayloadValue(item)
		}
		return output
	default:
		return typed
	}
}
