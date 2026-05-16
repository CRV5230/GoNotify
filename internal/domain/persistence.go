package domain

import "time"

const (
	DefaultAppID   = "app-default"
	DefaultAppName = "Default App"
)

const (
	AppStatusActive   = "active"
	AppStatusDisabled = "disabled"
	AppStatusPaused   = "paused"
)

const (
	AppKeyStatusActive   = "active"
	AppKeyStatusDisabled = "disabled"
)

const (
	OutboxTopicWebhookDispatch = "webhook.dispatch"
	OutboxStatusPending        = "pending"
	OutboxStatusProcessing     = "processing"
	OutboxStatusCompleted      = "completed"
	OutboxStatusFailed         = "failed"
	OutboxStatusCancelled      = "cancelled"
)

type App struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Status     string     `json:"status"`
	DisabledAt *time.Time `json:"disabled_at,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
}

type AppKey struct {
	ID          string     `json:"id"`
	AppID       string     `json:"app_id"`
	Name        string     `json:"name"`
	TokenHash   string     `json:"-"`
	TokenPrefix string     `json:"token_prefix"`
	Status      string     `json:"status"`
	LastUsedAt  *time.Time `json:"last_used_at,omitempty"`
	DisabledAt  *time.Time `json:"disabled_at,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

type OutboxEvent struct {
	ID                  string     `json:"id"`
	AppID               string     `json:"app_id"`
	TaskID              string     `json:"task_id"`
	Topic               string     `json:"topic"`
	Status              string     `json:"status"`
	LastError           string     `json:"last_error,omitempty"`
	CreatedAt           time.Time  `json:"created_at"`
	UpdatedAt           time.Time  `json:"updated_at"`
	ProcessingStartedAt *time.Time `json:"processing_started_at,omitempty"`
	CompletedAt         *time.Time `json:"completed_at,omitempty"`
}

type AuditLog struct {
	ID           string         `json:"id"`
	Actor        string         `json:"actor"`
	Action       string         `json:"action"`
	ResourceType string         `json:"resource_type"`
	ResourceID   string         `json:"resource_id"`
	AppID        string         `json:"app_id,omitempty"`
	Details      map[string]any `json:"details,omitempty"`
	CreatedAt    time.Time      `json:"created_at"`
}

type AuditLogFilter struct {
	AppID        string
	Action       string
	ResourceType string
	Limit        int
}
