package domain

import "time"

const (
	ChannelTypeWebhook = "webhook"
)

const (
	DeliveryStatePending    = "pending"
	DeliveryStateProcessing = "processing"
	DeliveryStateRetryWait  = "retry_wait"
	DeliveryStateSucceeded  = "succeeded"
	DeliveryStateDeadLetter = "dead_letter"
	DeliveryStateCancelled  = "cancelled"
)

const (
	AttemptStateProcessing = "processing"
	AttemptStateSucceeded  = "succeeded"
	AttemptStateFailed     = "failed"
	AttemptStateSuppressed = "suppressed"
	AttemptStateRecovered  = "recovered"
)

const (
	FailureClassRetryable = "retryable"
	FailureClassTerminal  = "terminal"
	FailureClassDuplicate = "duplicate_suppressed"
	FailureClassRecovered = "stale_claim_recovered"
	FailureClassPressure  = "pressure_deferred"
	FailureClassCancelled = "cancelled"
)

type Delivery struct {
	ID               string     `json:"id"`
	AppID            string     `json:"app_id"`
	TaskID           string     `json:"task_id"`
	OutboxID         string     `json:"outbox_id"`
	ChannelType      string     `json:"channel_type"`
	State            string     `json:"state"`
	IdempotencyKey   string     `json:"idempotency_key"`
	AttemptCount     int        `json:"attempt_count"`
	MaxAttempts      int        `json:"max_attempts"`
	LastHTTPStatus   int        `json:"last_http_status"`
	LastError        string     `json:"last_error,omitempty"`
	LastFailureClass string     `json:"last_failure_class,omitempty"`
	ClaimedBy        string     `json:"claimed_by,omitempty"`
	NextAttemptAt    time.Time  `json:"next_attempt_at"`
	ClaimedAt        *time.Time `json:"claimed_at,omitempty"`
	LastAttemptAt    *time.Time `json:"last_attempt_at,omitempty"`
	SucceededAt      *time.Time `json:"succeeded_at,omitempty"`
	DeadLetteredAt   *time.Time `json:"dead_lettered_at,omitempty"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
}

type DeliveryAttempt struct {
	ID             int64      `json:"id"`
	DeliveryID     string     `json:"delivery_id"`
	TaskID         string     `json:"task_id"`
	AttemptNumber  int        `json:"attempt_number"`
	State          string     `json:"state"`
	FailureClass   string     `json:"failure_class,omitempty"`
	IdempotencyKey string     `json:"idempotency_key"`
	HTTPStatus     int        `json:"http_status"`
	ErrorMessage   string     `json:"error_message,omitempty"`
	StartedAt      time.Time  `json:"started_at"`
	FinishedAt     *time.Time `json:"finished_at,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

type DeliveryJob struct {
	Task     WebhookTask     `json:"task"`
	Outbox   OutboxEvent     `json:"outbox"`
	Delivery Delivery        `json:"delivery"`
	Attempt  DeliveryAttempt `json:"attempt"`
}

type DeliverySummary struct {
	Delivery
	TargetURL  string `json:"target_url"`
	TaskStatus string `json:"task_status"`
}

type DeliveryDetail struct {
	Delivery Delivery          `json:"delivery"`
	Task     WebhookTask       `json:"task"`
	Outbox   OutboxEvent       `json:"outbox"`
	Attempts []DeliveryAttempt `json:"attempts"`
}

type DeliveryFilter struct {
	AppID  string
	State  string
	TaskID string
	Limit  int
}

type CompleteDeliveryInput struct {
	DeliveryID  string
	AttemptID   int64
	OutboxID    string
	TaskID      string
	ClaimedBy   string
	CompletedAt time.Time
	HTTPStatus  int
}

type FailDeliveryInput struct {
	DeliveryID    string
	AttemptID     int64
	OutboxID      string
	TaskID        string
	ClaimedBy     string
	FailedAt      time.Time
	HTTPStatus    int
	ErrorMessage  string
	FailureClass  string
	ShouldRetry   bool
	NextAttemptAt time.Time
}

type ReplayDeadLettersInput struct {
	AppID       string
	Limit       int
	RequestedAt time.Time
}

const (
	ReplayItemReplayed = "replayed"
	ReplayItemFailed   = "failed"
)

type ReplayDeadLetterItemResult struct {
	DeliveryID string    `json:"delivery_id"`
	TaskID     string    `json:"task_id,omitempty"`
	Status     string    `json:"status"`
	Delivery   *Delivery `json:"delivery,omitempty"`
	Error      string    `json:"error,omitempty"`
}

type ReplayDeadLettersResult struct {
	Items    []ReplayDeadLetterItemResult `json:"items"`
	Replayed int                          `json:"replayed"`
	Failed   int                          `json:"failed"`
}

type CleanupInput struct {
	Cutoff time.Time
	DryRun bool
	Limit  int
}

type CleanupResult struct {
	DryRun             bool      `json:"dry_run"`
	Cutoff             time.Time `json:"cutoff"`
	Limit              int       `json:"limit"`
	Attempts           int       `json:"attempts"`
	Deliveries         int       `json:"deliveries"`
	OutboxEvents       int       `json:"outbox_events"`
	Tasks              int       `json:"tasks"`
	TerminalCandidates int       `json:"terminal_candidates"`
}
