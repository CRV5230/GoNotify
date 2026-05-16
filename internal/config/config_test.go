package config

import (
	"strings"
	"testing"
	"time"
)

func TestLoadDefaults(t *testing.T) {
	t.Setenv("GONOTIFY_SERVICE_NAME", "")
	t.Setenv("GONOTIFY_HTTP_ADDR", "")
	t.Setenv("GONOTIFY_VERSION", "")
	t.Setenv("GONOTIFY_RUNTIME_MODE", "")
	t.Setenv("GONOTIFY_SHUTDOWN_TIMEOUT", "")
	t.Setenv("GONOTIFY_MYSQL_DSN", "")
	t.Setenv("GONOTIFY_DEFAULT_APP_ID", "")
	t.Setenv("GONOTIFY_DEFAULT_APP_NAME", "")
	t.Setenv("GONOTIFY_OPERATOR_TOKEN", "")
	t.Setenv("GONOTIFY_WEBHOOK_INGEST_TOKEN", "")
	t.Setenv("GONOTIFY_OUTBOX_POLL_INTERVAL", "")
	t.Setenv("GONOTIFY_OUTBOX_BATCH_SIZE", "")
	t.Setenv("GONOTIFY_DELIVERY_TIMEOUT", "")
	t.Setenv("GONOTIFY_PUBLIC_REQUEST_BODY_LIMIT_BYTES", "")
	t.Setenv("GONOTIFY_REDIS_ADDR", "")
	t.Setenv("GONOTIFY_WORKER_CONCURRENCY", "")
	t.Setenv("GONOTIFY_BATCH_MAX_ITEMS", "")
	t.Setenv("GONOTIFY_MAX_RETRIES", "")
	t.Setenv("GONOTIFY_DB_MAX_OPEN_CONNS", "")
	t.Setenv("GONOTIFY_DB_MAX_IDLE_CONNS", "")
	t.Setenv("GONOTIFY_DB_CONN_MAX_LIFETIME", "")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.ServiceName != "gonotify" {
		t.Fatalf("expected default service name gonotify, got %q", cfg.ServiceName)
	}
	if cfg.HTTPAddr != ":8080" {
		t.Fatalf("expected default http addr :8080, got %q", cfg.HTTPAddr)
	}
	if cfg.Version != "dev" {
		t.Fatalf("expected default version dev, got %q", cfg.Version)
	}
	if cfg.RuntimeMode != "all" {
		t.Fatalf("expected default runtime mode all, got %q", cfg.RuntimeMode)
	}
	if cfg.ShutdownTimeout != 10*time.Second {
		t.Fatalf("expected default shutdown timeout 10s, got %v", cfg.ShutdownTimeout)
	}
	if cfg.DefaultAppID != "app-default" {
		t.Fatalf("expected default app id app-default, got %q", cfg.DefaultAppID)
	}
	if cfg.OutboxBatchSize != 10 {
		t.Fatalf("expected default outbox batch size 10, got %d", cfg.OutboxBatchSize)
	}
	if cfg.PublicRequestBodyLimitBytes != 1<<20 {
		t.Fatalf("expected default body limit 1MiB, got %d", cfg.PublicRequestBodyLimitBytes)
	}
	if cfg.RedisAddr != "127.0.0.1:6379" {
		t.Fatalf("expected default redis addr, got %q", cfg.RedisAddr)
	}
	if cfg.WorkerConcurrency != 4 {
		t.Fatalf("expected default worker concurrency 4, got %d", cfg.WorkerConcurrency)
	}
	if cfg.BatchMaxItems != 100 {
		t.Fatalf("expected default batch max items 100, got %d", cfg.BatchMaxItems)
	}
	if cfg.MaxRetries != 10 {
		t.Fatalf("expected default max retries cap 10, got %d", cfg.MaxRetries)
	}
	if cfg.DBMaxOpenConns != 10 || cfg.DBMaxIdleConns != 10 || cfg.DBConnMaxLifetime != 5*time.Minute {
		t.Fatalf("expected default db pool config, got open=%d idle=%d lifetime=%v", cfg.DBMaxOpenConns, cfg.DBMaxIdleConns, cfg.DBConnMaxLifetime)
	}
}

func TestLoadFromEnv(t *testing.T) {
	t.Setenv("GONOTIFY_SERVICE_NAME", "GoNotifyX")
	t.Setenv("GONOTIFY_HTTP_ADDR", ":9090")
	t.Setenv("GONOTIFY_VERSION", "v0.1.0")
	t.Setenv("GONOTIFY_RUNTIME_MODE", "worker")
	t.Setenv("GONOTIFY_AUTO_MIGRATE", "false")
	t.Setenv("GONOTIFY_ENSURE_DEFAULT_APP", "false")
	t.Setenv("GONOTIFY_SHUTDOWN_TIMEOUT", "15s")
	t.Setenv("GONOTIFY_MYSQL_DSN", "user:pass@tcp(localhost:3306)/gonotify?parseTime=true")
	t.Setenv("GONOTIFY_DEFAULT_APP_ID", "app-demo")
	t.Setenv("GONOTIFY_DEFAULT_APP_NAME", "Demo App")
	t.Setenv("GONOTIFY_OPERATOR_TOKEN", "secret")
	t.Setenv("GONOTIFY_WEBHOOK_INGEST_TOKEN", "ingest-secret")
	t.Setenv("GONOTIFY_OUTBOX_POLL_INTERVAL", "2s")
	t.Setenv("GONOTIFY_OUTBOX_BATCH_SIZE", "7")
	t.Setenv("GONOTIFY_DELIVERY_TIMEOUT", "8s")
	t.Setenv("GONOTIFY_RETRY_BASE_INTERVAL", "2s")
	t.Setenv("GONOTIFY_RETRY_MAX_INTERVAL", "20s")
	t.Setenv("GONOTIFY_STALE_CLAIM_TIMEOUT", "30s")
	t.Setenv("GONOTIFY_PUBLIC_REQUEST_BODY_LIMIT_BYTES", "2048")
	t.Setenv("GONOTIFY_REDIS_ADDR", "127.0.0.1:6380")
	t.Setenv("GONOTIFY_REDIS_DB", "2")
	t.Setenv("GONOTIFY_REDIS_TIMEOUT", "250ms")
	t.Setenv("GONOTIFY_WORKER_CONCURRENCY", "9")
	t.Setenv("GONOTIFY_DISPATCH_GLOBAL_CONCURRENCY", "20")
	t.Setenv("GONOTIFY_DISPATCH_TARGET_CONCURRENCY", "3")
	t.Setenv("GONOTIFY_INGRESS_RATE_LIMIT", "100")
	t.Setenv("GONOTIFY_HOTSPOT_RATE_LIMIT", "10")
	t.Setenv("GONOTIFY_PRESSURE_WINDOW", "500ms")
	t.Setenv("GONOTIFY_DEDUPE_RESERVATION_TTL", "2m")
	t.Setenv("GONOTIFY_BATCH_MAX_ITEMS", "25")
	t.Setenv("GONOTIFY_MAX_RETRIES", "7")
	t.Setenv("GONOTIFY_DB_MAX_OPEN_CONNS", "30")
	t.Setenv("GONOTIFY_DB_MAX_IDLE_CONNS", "15")
	t.Setenv("GONOTIFY_DB_CONN_MAX_LIFETIME", "10m")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.ServiceName != "GoNotifyX" {
		t.Fatalf("expected env service name, got %q", cfg.ServiceName)
	}
	if cfg.HTTPAddr != ":9090" {
		t.Fatalf("expected env http addr, got %q", cfg.HTTPAddr)
	}
	if cfg.Version != "v0.1.0" {
		t.Fatalf("expected env version, got %q", cfg.Version)
	}
	if cfg.RuntimeMode != "worker" || cfg.RunsHTTP() || !cfg.RunsWorker() {
		t.Fatalf("expected worker runtime mode flags, got mode=%q http=%t worker=%t", cfg.RuntimeMode, cfg.RunsHTTP(), cfg.RunsWorker())
	}
	if cfg.AutoMigrate || cfg.EnsureDefaultApp {
		t.Fatalf("expected explicit worker startup side-effects disabled, got migrate=%t seed=%t", cfg.AutoMigrate, cfg.EnsureDefaultApp)
	}
	if cfg.ShutdownTimeout != 15*time.Second {
		t.Fatalf("expected env shutdown timeout 15s, got %v", cfg.ShutdownTimeout)
	}
	if cfg.MySQLDSN == "" {
		t.Fatal("expected mysql dsn from env")
	}
	if cfg.DefaultAppID != "app-demo" {
		t.Fatalf("expected app-demo, got %q", cfg.DefaultAppID)
	}
	if cfg.OutboxPollInterval != 2*time.Second {
		t.Fatalf("expected poll interval 2s, got %v", cfg.OutboxPollInterval)
	}
	if cfg.OutboxBatchSize != 7 {
		t.Fatalf("expected outbox batch size 7, got %d", cfg.OutboxBatchSize)
	}
	if cfg.DeliveryTimeout != 8*time.Second {
		t.Fatalf("expected delivery timeout 8s, got %v", cfg.DeliveryTimeout)
	}
	if cfg.OperatorToken != "secret" {
		t.Fatalf("expected operator token loaded")
	}
	if cfg.WebhookIngestToken != "ingest-secret" {
		t.Fatalf("expected ingest token loaded")
	}
	if cfg.PublicRequestBodyLimitBytes != 2048 {
		t.Fatalf("expected body limit 2048, got %d", cfg.PublicRequestBodyLimitBytes)
	}
	if cfg.RedisAddr != "127.0.0.1:6380" || cfg.RedisDB != 2 || cfg.RedisTimeout != 250*time.Millisecond {
		t.Fatalf("expected redis config loaded, got addr=%q db=%d timeout=%v", cfg.RedisAddr, cfg.RedisDB, cfg.RedisTimeout)
	}
	if cfg.WorkerConcurrency != 9 || cfg.DispatchGlobalConcurrency != 20 || cfg.DispatchTargetConcurrency != 3 {
		t.Fatalf("expected concurrency config loaded, got worker=%d global=%d target=%d", cfg.WorkerConcurrency, cfg.DispatchGlobalConcurrency, cfg.DispatchTargetConcurrency)
	}
	if cfg.IngressRateLimit != 100 || cfg.HotspotRateLimit != 10 || cfg.PressureWindow != 500*time.Millisecond || cfg.DedupeReservationTTL != 2*time.Minute {
		t.Fatalf("expected pressure config loaded, got ingress=%d hotspot=%d window=%v ttl=%v", cfg.IngressRateLimit, cfg.HotspotRateLimit, cfg.PressureWindow, cfg.DedupeReservationTTL)
	}
	if cfg.BatchMaxItems != 25 {
		t.Fatalf("expected batch max items 25, got %d", cfg.BatchMaxItems)
	}
	if cfg.MaxRetries != 7 {
		t.Fatalf("expected max retries cap 7, got %d", cfg.MaxRetries)
	}
	if cfg.DBMaxOpenConns != 30 || cfg.DBMaxIdleConns != 15 || cfg.DBConnMaxLifetime != 10*time.Minute {
		t.Fatalf("expected db pool config loaded, got open=%d idle=%d lifetime=%v", cfg.DBMaxOpenConns, cfg.DBMaxIdleConns, cfg.DBConnMaxLifetime)
	}
}

func TestLoadRejectsInvalidParsedValues(t *testing.T) {
	t.Setenv("GONOTIFY_OUTBOX_BATCH_SIZE", "abc")
	t.Setenv("GONOTIFY_DELIVERY_TIMEOUT", "not-a-duration")
	t.Setenv("GONOTIFY_ALLOW_PRIVATE_TARGETS", "maybe")
	t.Setenv("GONOTIFY_REDIS_DB", "-1")
	_, err := Load()
	if err == nil {
		t.Fatal("expected parse error")
	}
	msg := err.Error()
	for _, expect := range []string{"GONOTIFY_OUTBOX_BATCH_SIZE", "GONOTIFY_DELIVERY_TIMEOUT", "GONOTIFY_ALLOW_PRIVATE_TARGETS", "GONOTIFY_REDIS_DB"} {
		if !strings.Contains(msg, expect) {
			t.Fatalf("expected parse error to mention %s, got %q", expect, msg)
		}
	}
}

func TestValidateRejectsUnsafeConfiguration(t *testing.T) {
	cfg := Config{
		HTTPAddr:                    "bad-addr",
		RuntimeMode:                 "nope",
		DeliveryTimeout:             5 * time.Second,
		RetryBaseInterval:           2 * time.Second,
		RetryMaxInterval:            time.Second,
		StaleClaimTimeout:           4 * time.Second,
		PublicRequestBodyLimitBytes: 0,
		BatchMaxItems:               0,
		RedisAddr:                   "",
		RedisTimeout:                0,
		WorkerConcurrency:           0,
		DispatchGlobalConcurrency:   0,
		DispatchTargetConcurrency:   0,
		PressureWindow:              0,
		DedupeReservationTTL:        0,
		MaxRetries:                  0,
		DBMaxOpenConns:              0,
		DBMaxIdleConns:              -1,
		DBConnMaxLifetime:           0,
	}
	err := cfg.Validate()
	if err == nil {
		t.Fatal("expected validation error")
	}
	msg := err.Error()
	for _, expect := range []string{"GONOTIFY_MYSQL_DSN", "GONOTIFY_OPERATOR_TOKEN", "GONOTIFY_WEBHOOK_INGEST_TOKEN", "GONOTIFY_RUNTIME_MODE", "GONOTIFY_HTTP_ADDR", "GONOTIFY_RETRY_MAX_INTERVAL", "GONOTIFY_STALE_CLAIM_TIMEOUT", "GONOTIFY_PUBLIC_REQUEST_BODY_LIMIT_BYTES", "GONOTIFY_BATCH_MAX_ITEMS", "GONOTIFY_REDIS_ADDR", "GONOTIFY_REDIS_TIMEOUT", "GONOTIFY_WORKER_CONCURRENCY", "GONOTIFY_DISPATCH_GLOBAL_CONCURRENCY", "GONOTIFY_DISPATCH_TARGET_CONCURRENCY", "GONOTIFY_PRESSURE_WINDOW", "GONOTIFY_DEDUPE_RESERVATION_TTL", "GONOTIFY_MAX_RETRIES", "GONOTIFY_DB_MAX_OPEN_CONNS", "GONOTIFY_DB_MAX_IDLE_CONNS", "GONOTIFY_DB_CONN_MAX_LIFETIME"} {
		if !strings.Contains(msg, expect) {
			t.Fatalf("expected validation error to mention %s, got %q", expect, msg)
		}
	}
}
