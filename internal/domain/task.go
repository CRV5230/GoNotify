package domain

import "time"

const (
	StatusPending    = "pending"
	StatusProcessing = "processing"
	StatusSucceeded  = "succeeded"
	StatusFailed     = "failed"
	StatusDeadLetter = "dead_letter"
	StatusCancelled  = "cancelled"
)

type WebhookTask struct {
	ID         string         `json:"id"`
	AppID      string         `json:"app_id"`
	TargetURL  string         `json:"target_url"`
	DedupeKey  string         `json:"dedupe_key,omitempty"`
	Payload    map[string]any `json:"payload"`
	Status     string         `json:"status"`
	MaxRetries int            `json:"max_retries"`
	RetryCount int            `json:"retry_count"`
	CreatedAt  time.Time      `json:"created_at"`
	UpdatedAt  time.Time      `json:"updated_at"`
	LastError  string         `json:"last_error,omitempty"`
}

type TaskFilter struct {
	AppID string
	Limit int
}
