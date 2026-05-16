package config

import (
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"gonotify/internal/domain"
)

type Config struct {
	ServiceName                 string
	HTTPAddr                    string
	Version                     string
	RuntimeMode                 string
	AutoMigrate                 bool
	EnsureDefaultApp            bool
	MySQLDSN                    string
	DefaultAppID                string
	DefaultAppName              string
	OperatorToken               string
	WebhookIngestToken          string
	AllowPrivateTargets         bool
	RedisAddr                   string
	RedisPassword               string
	RedisDB                     int
	RedisTimeout                time.Duration
	DBMaxOpenConns              int
	DBMaxIdleConns              int
	DBConnMaxLifetime           time.Duration
	WorkerConcurrency           int
	DispatchGlobalConcurrency   int
	DispatchTargetConcurrency   int
	IngressRateLimit            int
	HotspotRateLimit            int
	PressureWindow              time.Duration
	DedupeReservationTTL        time.Duration
	ShutdownTimeout             time.Duration
	ReadTimeout                 time.Duration
	WriteTimeout                time.Duration
	IdleTimeout                 time.Duration
	ReadHeaderTimeout           time.Duration
	OutboxPollInterval          time.Duration
	OutboxBatchSize             int
	DeliveryTimeout             time.Duration
	RetryBaseInterval           time.Duration
	RetryMaxInterval            time.Duration
	StaleClaimTimeout           time.Duration
	PublicRequestBodyLimitBytes int64
	BatchMaxItems               int
	MaxRetries                  int
}

type ValidationError struct {
	Problems []string
}

func (e *ValidationError) Error() string {
	return "invalid configuration: " + strings.Join(e.Problems, "; ")
}

func Load() (Config, error) {
	cfg := Config{
		ServiceName:                 getEnv("GONOTIFY_SERVICE_NAME", "gonotify"),
		HTTPAddr:                    getEnv("GONOTIFY_HTTP_ADDR", ":8080"),
		Version:                     getEnv("GONOTIFY_VERSION", "dev"),
		RuntimeMode:                 getEnv("GONOTIFY_RUNTIME_MODE", "all"),
		MySQLDSN:                    strings.TrimSpace(os.Getenv("GONOTIFY_MYSQL_DSN")),
		DefaultAppID:                getEnv("GONOTIFY_DEFAULT_APP_ID", domain.DefaultAppID),
		DefaultAppName:              getEnv("GONOTIFY_DEFAULT_APP_NAME", domain.DefaultAppName),
		OperatorToken:               strings.TrimSpace(os.Getenv("GONOTIFY_OPERATOR_TOKEN")),
		WebhookIngestToken:          strings.TrimSpace(os.Getenv("GONOTIFY_WEBHOOK_INGEST_TOKEN")),
		AllowPrivateTargets:         false,
		RedisAddr:                   getEnv("GONOTIFY_REDIS_ADDR", "127.0.0.1:6379"),
		RedisPassword:               strings.TrimSpace(os.Getenv("GONOTIFY_REDIS_PASSWORD")),
		RedisDB:                     0,
		RedisTimeout:                time.Second,
		DBMaxOpenConns:              10,
		DBMaxIdleConns:              10,
		DBConnMaxLifetime:           5 * time.Minute,
		WorkerConcurrency:           4,
		DispatchGlobalConcurrency:   32,
		DispatchTargetConcurrency:   8,
		IngressRateLimit:            0,
		HotspotRateLimit:            0,
		PressureWindow:              time.Second,
		DedupeReservationTTL:        time.Minute,
		ShutdownTimeout:             10 * time.Second,
		ReadTimeout:                 10 * time.Second,
		WriteTimeout:                10 * time.Second,
		IdleTimeout:                 60 * time.Second,
		ReadHeaderTimeout:           5 * time.Second,
		OutboxPollInterval:          time.Second,
		OutboxBatchSize:             10,
		DeliveryTimeout:             5 * time.Second,
		RetryBaseInterval:           time.Second,
		RetryMaxInterval:            30 * time.Second,
		StaleClaimTimeout:           30 * time.Second,
		PublicRequestBodyLimitBytes: 1 << 20,
		BatchMaxItems:               100,
		MaxRetries:                  10,
	}
	cfg.AutoMigrate = cfg.RuntimeMode != "worker"
	cfg.EnsureDefaultApp = cfg.RuntimeMode != "worker"

	var errs []string
	loadDurationEnv("GONOTIFY_SHUTDOWN_TIMEOUT", &cfg.ShutdownTimeout, &errs)
	loadDurationEnv("GONOTIFY_READ_TIMEOUT", &cfg.ReadTimeout, &errs)
	loadDurationEnv("GONOTIFY_WRITE_TIMEOUT", &cfg.WriteTimeout, &errs)
	loadDurationEnv("GONOTIFY_IDLE_TIMEOUT", &cfg.IdleTimeout, &errs)
	loadDurationEnv("GONOTIFY_READ_HEADER_TIMEOUT", &cfg.ReadHeaderTimeout, &errs)
	loadDurationEnv("GONOTIFY_OUTBOX_POLL_INTERVAL", &cfg.OutboxPollInterval, &errs)
	loadIntEnv("GONOTIFY_OUTBOX_BATCH_SIZE", &cfg.OutboxBatchSize, &errs)
	loadDurationEnv("GONOTIFY_DELIVERY_TIMEOUT", &cfg.DeliveryTimeout, &errs)
	loadDurationEnv("GONOTIFY_RETRY_BASE_INTERVAL", &cfg.RetryBaseInterval, &errs)
	loadDurationEnv("GONOTIFY_RETRY_MAX_INTERVAL", &cfg.RetryMaxInterval, &errs)
	loadDurationEnv("GONOTIFY_STALE_CLAIM_TIMEOUT", &cfg.StaleClaimTimeout, &errs)
	loadInt64Env("GONOTIFY_PUBLIC_REQUEST_BODY_LIMIT_BYTES", &cfg.PublicRequestBodyLimitBytes, &errs)
	loadIntEnv("GONOTIFY_BATCH_MAX_ITEMS", &cfg.BatchMaxItems, &errs)
	loadBoolEnv("GONOTIFY_ALLOW_PRIVATE_TARGETS", &cfg.AllowPrivateTargets, &errs)
	loadBoolEnv("GONOTIFY_AUTO_MIGRATE", &cfg.AutoMigrate, &errs)
	loadBoolEnv("GONOTIFY_ENSURE_DEFAULT_APP", &cfg.EnsureDefaultApp, &errs)
	loadNonNegativeIntEnv("GONOTIFY_REDIS_DB", &cfg.RedisDB, &errs)
	loadDurationEnv("GONOTIFY_REDIS_TIMEOUT", &cfg.RedisTimeout, &errs)
	loadIntEnv("GONOTIFY_DB_MAX_OPEN_CONNS", &cfg.DBMaxOpenConns, &errs)
	loadNonNegativeIntEnv("GONOTIFY_DB_MAX_IDLE_CONNS", &cfg.DBMaxIdleConns, &errs)
	loadDurationEnv("GONOTIFY_DB_CONN_MAX_LIFETIME", &cfg.DBConnMaxLifetime, &errs)
	loadIntEnv("GONOTIFY_WORKER_CONCURRENCY", &cfg.WorkerConcurrency, &errs)
	loadIntEnv("GONOTIFY_DISPATCH_GLOBAL_CONCURRENCY", &cfg.DispatchGlobalConcurrency, &errs)
	loadIntEnv("GONOTIFY_DISPATCH_TARGET_CONCURRENCY", &cfg.DispatchTargetConcurrency, &errs)
	loadNonNegativeIntEnv("GONOTIFY_INGRESS_RATE_LIMIT", &cfg.IngressRateLimit, &errs)
	loadNonNegativeIntEnv("GONOTIFY_HOTSPOT_RATE_LIMIT", &cfg.HotspotRateLimit, &errs)
	loadDurationEnv("GONOTIFY_PRESSURE_WINDOW", &cfg.PressureWindow, &errs)
	loadDurationEnv("GONOTIFY_DEDUPE_RESERVATION_TTL", &cfg.DedupeReservationTTL, &errs)
	loadIntEnv("GONOTIFY_MAX_RETRIES", &cfg.MaxRetries, &errs)

	if len(errs) > 0 {
		return cfg, &ValidationError{Problems: errs}
	}
	return cfg, nil
}

func (c Config) Validate() error {
	problems := make([]string, 0)
	if strings.TrimSpace(c.MySQLDSN) == "" {
		problems = append(problems, "GONOTIFY_MYSQL_DSN is required")
	}
	if strings.TrimSpace(c.OperatorToken) == "" {
		problems = append(problems, "GONOTIFY_OPERATOR_TOKEN is required for protected operator routes")
	}
	if strings.TrimSpace(c.WebhookIngestToken) == "" {
		problems = append(problems, "GONOTIFY_WEBHOOK_INGEST_TOKEN is required for webhook creation")
	}
	if c.RuntimeMode != "all" && c.RuntimeMode != "server" && c.RuntimeMode != "worker" {
		problems = append(problems, "GONOTIFY_RUNTIME_MODE must be one of: all, server, worker")
	}
	if strings.TrimSpace(c.HTTPAddr) == "" {
		problems = append(problems, "GONOTIFY_HTTP_ADDR must not be empty")
	} else if _, _, err := net.SplitHostPort(normalizeAddr(c.HTTPAddr)); err != nil {
		problems = append(problems, fmt.Sprintf("GONOTIFY_HTTP_ADDR must be a valid listen address: %v", err))
	}
	if c.OutboxBatchSize <= 0 {
		problems = append(problems, "GONOTIFY_OUTBOX_BATCH_SIZE must be > 0")
	}
	if c.DeliveryTimeout <= 0 {
		problems = append(problems, "GONOTIFY_DELIVERY_TIMEOUT must be > 0")
	}
	if c.RetryBaseInterval <= 0 {
		problems = append(problems, "GONOTIFY_RETRY_BASE_INTERVAL must be > 0")
	}
	if c.RetryMaxInterval < c.RetryBaseInterval {
		problems = append(problems, "GONOTIFY_RETRY_MAX_INTERVAL must be >= GONOTIFY_RETRY_BASE_INTERVAL")
	}
	if c.StaleClaimTimeout <= c.DeliveryTimeout {
		problems = append(problems, "GONOTIFY_STALE_CLAIM_TIMEOUT must be greater than GONOTIFY_DELIVERY_TIMEOUT to avoid premature recovery")
	}
	if c.PublicRequestBodyLimitBytes <= 0 {
		problems = append(problems, "GONOTIFY_PUBLIC_REQUEST_BODY_LIMIT_BYTES must be > 0")
	}
	if c.BatchMaxItems <= 0 {
		problems = append(problems, "GONOTIFY_BATCH_MAX_ITEMS must be > 0")
	}
	if strings.TrimSpace(c.RedisAddr) == "" {
		problems = append(problems, "GONOTIFY_REDIS_ADDR must not be empty")
	}
	if c.RedisDB < 0 {
		problems = append(problems, "GONOTIFY_REDIS_DB must be >= 0")
	}
	if c.RedisTimeout <= 0 {
		problems = append(problems, "GONOTIFY_REDIS_TIMEOUT must be > 0")
	}
	if c.DBMaxOpenConns <= 0 {
		problems = append(problems, "GONOTIFY_DB_MAX_OPEN_CONNS must be > 0")
	}
	if c.DBMaxIdleConns < 0 {
		problems = append(problems, "GONOTIFY_DB_MAX_IDLE_CONNS must be >= 0")
	}
	if c.DBMaxOpenConns > 0 && c.DBMaxIdleConns > c.DBMaxOpenConns {
		problems = append(problems, "GONOTIFY_DB_MAX_IDLE_CONNS must be <= GONOTIFY_DB_MAX_OPEN_CONNS")
	}
	if c.DBConnMaxLifetime <= 0 {
		problems = append(problems, "GONOTIFY_DB_CONN_MAX_LIFETIME must be > 0")
	}
	if c.WorkerConcurrency <= 0 {
		problems = append(problems, "GONOTIFY_WORKER_CONCURRENCY must be > 0")
	}
	if c.DispatchGlobalConcurrency <= 0 {
		problems = append(problems, "GONOTIFY_DISPATCH_GLOBAL_CONCURRENCY must be > 0")
	}
	if c.DispatchTargetConcurrency <= 0 {
		problems = append(problems, "GONOTIFY_DISPATCH_TARGET_CONCURRENCY must be > 0")
	}
	if c.PressureWindow <= 0 {
		problems = append(problems, "GONOTIFY_PRESSURE_WINDOW must be > 0")
	}
	if c.DedupeReservationTTL <= 0 {
		problems = append(problems, "GONOTIFY_DEDUPE_RESERVATION_TTL must be > 0")
	}
	if c.MaxRetries <= 0 {
		problems = append(problems, "GONOTIFY_MAX_RETRIES must be > 0")
	}
	if len(problems) > 0 {
		return &ValidationError{Problems: problems}
	}
	return nil
}

func (c Config) RunsHTTP() bool {
	return c.RuntimeMode == "all" || c.RuntimeMode == "server"
}

func (c Config) RunsWorker() bool {
	return c.RuntimeMode == "all" || c.RuntimeMode == "worker"
}

func (c Config) SafeSummary() map[string]any {
	return map[string]any{
		"service_name":                    c.ServiceName,
		"http_addr":                       c.HTTPAddr,
		"version":                         c.Version,
		"runtime_mode":                    c.RuntimeMode,
		"auto_migrate":                    c.AutoMigrate,
		"ensure_default_app":              c.EnsureDefaultApp,
		"default_app_id":                  c.DefaultAppID,
		"shutdown_timeout":                c.ShutdownTimeout.String(),
		"outbox_poll_interval":            c.OutboxPollInterval.String(),
		"outbox_batch_size":               c.OutboxBatchSize,
		"delivery_timeout":                c.DeliveryTimeout.String(),
		"retry_base_interval":             c.RetryBaseInterval.String(),
		"retry_max_interval":              c.RetryMaxInterval.String(),
		"stale_claim_timeout":             c.StaleClaimTimeout.String(),
		"public_request_body_limit_bytes": c.PublicRequestBodyLimitBytes,
		"batch_max_items":                 c.BatchMaxItems,
		"operator_token_configured":       c.OperatorToken != "",
		"webhook_ingest_token_configured": c.WebhookIngestToken != "",
		"allow_private_targets":           c.AllowPrivateTargets,
		"mysql_configured":                c.MySQLDSN != "",
		"redis_addr":                      c.RedisAddr,
		"redis_db":                        c.RedisDB,
		"redis_timeout":                   c.RedisTimeout.String(),
		"db_max_open_conns":               c.DBMaxOpenConns,
		"db_max_idle_conns":               c.DBMaxIdleConns,
		"db_conn_max_lifetime":            c.DBConnMaxLifetime.String(),
		"worker_concurrency":              c.WorkerConcurrency,
		"dispatch_global_concurrency":     c.DispatchGlobalConcurrency,
		"dispatch_target_concurrency":     c.DispatchTargetConcurrency,
		"ingress_rate_limit":              c.IngressRateLimit,
		"hotspot_rate_limit":              c.HotspotRateLimit,
		"pressure_window":                 c.PressureWindow.String(),
		"dedupe_reservation_ttl":          c.DedupeReservationTTL.String(),
		"max_retries":                     c.MaxRetries,
	}
}

func normalizeAddr(addr string) string {
	if strings.HasPrefix(addr, ":") {
		return "0.0.0.0" + addr
	}
	return addr
}

func IsValidationError(err error) bool {
	var target *ValidationError
	return errors.As(err, &target)
}

func getEnv(key, fallback string) string {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	return value
}

func loadDurationEnv(key string, target *time.Duration, errs *[]string) {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return
	}
	parsed, err := time.ParseDuration(raw)
	if err != nil {
		*errs = append(*errs, fmt.Sprintf("%s must be a valid duration: %v", key, err))
		return
	}
	*target = parsed
}

func loadIntEnv(key string, target *int, errs *[]string) {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return
	}
	parsed, err := strconv.Atoi(raw)
	if err != nil {
		*errs = append(*errs, fmt.Sprintf("%s must be a valid integer: %v", key, err))
		return
	}
	if parsed <= 0 {
		*errs = append(*errs, fmt.Sprintf("%s must be > 0", key))
		return
	}
	*target = parsed
}

func loadNonNegativeIntEnv(key string, target *int, errs *[]string) {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return
	}
	parsed, err := strconv.Atoi(raw)
	if err != nil {
		*errs = append(*errs, fmt.Sprintf("%s must be a valid integer: %v", key, err))
		return
	}
	if parsed < 0 {
		*errs = append(*errs, fmt.Sprintf("%s must be >= 0", key))
		return
	}
	*target = parsed
}

func loadInt64Env(key string, target *int64, errs *[]string) {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return
	}
	parsed, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		*errs = append(*errs, fmt.Sprintf("%s must be a valid integer: %v", key, err))
		return
	}
	if parsed <= 0 {
		*errs = append(*errs, fmt.Sprintf("%s must be > 0", key))
		return
	}
	*target = parsed
}

func loadBoolEnv(key string, target *bool, errs *[]string) {
	raw := strings.TrimSpace(strings.ToLower(os.Getenv(key)))
	if raw == "" {
		return
	}
	switch raw {
	case "1", "true", "yes", "on":
		*target = true
	case "0", "false", "no", "off":
		*target = false
	default:
		*errs = append(*errs, fmt.Sprintf("%s must be a valid boolean", key))
	}
}
