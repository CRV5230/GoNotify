package app

import (
	"context"
	"testing"
	"time"

	"gonotify/internal/config"
)

type fakeWorkerHealth struct {
	healthy bool
	checks  map[string]string
}

func (f fakeWorkerHealth) Ready(context.Context) (bool, map[string]string) {
	return f.healthy, f.checks
}

func TestBuildRuntimeRejectsInvalidConfigBeforeBoot(t *testing.T) {
	_, err := BuildRuntime(context.Background(), config.Config{HTTPAddr: ":8080", DeliveryTimeout: 5 * time.Second, RetryBaseInterval: time.Second, RetryMaxInterval: 500 * time.Millisecond, StaleClaimTimeout: 4 * time.Second, PublicRequestBodyLimitBytes: 1})
	if err == nil {
		t.Fatal("expected invalid config error")
	}
	if !config.IsValidationError(err) {
		t.Fatalf("expected validation error, got %T", err)
	}
}

func TestRuntimeStatusServiceDiagnosticsAreBounded(t *testing.T) {
	svc := NewRuntimeStatusService(config.Config{ServiceName: "gonotify", HTTPAddr: ":8080", Version: "dev", OperatorToken: "secret", MySQLDSN: "user:pass@tcp(localhost:3306)/gonotify"}, func(context.Context) error { return nil })
	diag := svc.Diagnostics(context.Background())
	cfg, ok := diag["config"].(map[string]any)
	if !ok {
		t.Fatalf("expected config summary map, got %#v", diag["config"])
	}
	if _, exists := cfg["operator_token"]; exists {
		t.Fatal("did not expect operator token to be exposed")
	}
	if _, exists := cfg["mysql_dsn"]; exists {
		t.Fatal("did not expect mysql dsn to be exposed")
	}
	if ready, ok := diag["ready"].(bool); !ok || !ready {
		t.Fatalf("expected ready=true, got %#v", diag["ready"])
	}
}

func TestRuntimeStatusServiceReadinessIncludesWorkerHealth(t *testing.T) {
	svc := NewRuntimeStatusServiceWithWorkerHealth(
		config.Config{ServiceName: "gonotify", HTTPAddr: ":8080", Version: "dev", OperatorToken: "secret", MySQLDSN: "dsn"},
		func(context.Context) error { return nil },
		fakeWorkerHealth{healthy: false, checks: map[string]string{"worker": "failed"}},
	)
	ready, checks := svc.Ready(context.Background())
	if ready {
		t.Fatalf("expected readiness false when worker health fails, checks=%#v", checks)
	}
	if checks["worker"] != "failed" {
		t.Fatalf("expected worker check in readiness, got %#v", checks)
	}
}

func TestRuntimeStatusServiceReadinessIgnoresTypedNilWorker(t *testing.T) {
	var worker *WorkerHealth
	svc := NewRuntimeStatusServiceWithGuardAndWorkerHealth(
		config.Config{ServiceName: "gonotify", HTTPAddr: ":8080", Version: "dev", OperatorToken: "secret", MySQLDSN: "dsn"},
		func(context.Context) error { return nil },
		nil,
		worker,
	)
	ready, checks := svc.Ready(context.Background())
	if !ready {
		t.Fatalf("expected readiness true without a worker in server-only mode, checks=%#v", checks)
	}
	if _, exists := checks["worker"]; exists {
		t.Fatalf("did not expect worker check without a worker in server-only mode, got %#v", checks)
	}
}
