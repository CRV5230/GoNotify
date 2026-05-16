package repository

import (
	"context"
	"errors"
	"time"

	"gonotify/internal/domain"
)

var ErrTaskNotFound = errors.New("task not found")
var ErrAppNotFound = errors.New("app not found")
var ErrAppKeyNotFound = errors.New("app key not found")
var ErrOutboxNotFound = errors.New("outbox not found")
var ErrDeliveryNotFound = errors.New("delivery not found")
var ErrDeliveryConflict = errors.New("delivery action conflict")
var ErrDeliveryDuplicateSuppressed = errors.New("delivery replay suppressed by idempotency contract")

type TaskRepository interface {
	Create(ctx context.Context, task domain.WebhookTask, outbox domain.OutboxEvent, delivery domain.Delivery) error
	CreateIdempotent(ctx context.Context, task domain.WebhookTask, outbox domain.OutboxEvent, delivery domain.Delivery) (domain.WebhookTask, bool, error)
	GetByID(ctx context.Context, id string) (domain.WebhookTask, error)
	FindByDedupeKey(ctx context.Context, appID, dedupeKey string) (domain.WebhookTask, error)
	ListByApp(ctx context.Context, filter domain.TaskFilter) ([]domain.WebhookTask, error)
}

type AppRepository interface {
	EnsureApp(ctx context.Context, app domain.App) error
	CreateApp(ctx context.Context, app domain.App) error
	GetApp(ctx context.Context, id string) (domain.App, error)
	ListApps(ctx context.Context, limit int) ([]domain.App, error)
	SetAppStatus(ctx context.Context, id, status string, updatedAt time.Time) (domain.App, error)
	CreateAppKey(ctx context.Context, key domain.AppKey) error
	RotateAppKey(ctx context.Context, key domain.AppKey, rotatedAt time.Time) error
	GetAppKeyByHash(ctx context.Context, tokenHash string) (domain.AppKey, error)
	ListAppKeys(ctx context.Context, appID string) ([]domain.AppKey, error)
	DisableAppKey(ctx context.Context, id string, disabledAt time.Time) (domain.AppKey, error)
	DisableActiveAppKeys(ctx context.Context, appID string, disabledAt time.Time) (int, error)
	TouchAppKey(ctx context.Context, id string, usedAt time.Time) error
}

type DeliveryRepository interface {
	RecoverStaleDeliveries(ctx context.Context, staleBefore, now time.Time) (int, error)
	ClaimDeliveries(ctx context.Context, workerID string, limit int, now time.Time) ([]domain.DeliveryJob, error)
	CompleteDelivery(ctx context.Context, input domain.CompleteDeliveryInput) error
	FailDelivery(ctx context.Context, input domain.FailDeliveryInput) error
	ListDeliveries(ctx context.Context, filter domain.DeliveryFilter) ([]domain.DeliverySummary, error)
	GetDelivery(ctx context.Context, id string) (domain.DeliveryDetail, error)
	RetryDelivery(ctx context.Context, id string, requestedAt time.Time) (domain.Delivery, error)
	ReplayDelivery(ctx context.Context, id string, requestedAt time.Time) (domain.Delivery, error)
	CancelDelivery(ctx context.Context, id string, requestedAt time.Time) (domain.Delivery, error)
	ReplayDeadLetters(ctx context.Context, input domain.ReplayDeadLettersInput) (domain.ReplayDeadLettersResult, error)
	Cleanup(ctx context.Context, input domain.CleanupInput) (domain.CleanupResult, error)
}

type AuditRepository interface {
	RecordAuditLog(ctx context.Context, log domain.AuditLog) error
	ListAuditLogs(ctx context.Context, filter domain.AuditLogFilter) ([]domain.AuditLog, error)
}
