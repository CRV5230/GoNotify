package app

import (
	"context"
	"reflect"
	"sync"
	"time"

	"gonotify/internal/config"
	"gonotify/internal/pressure"
)

type RuntimeStatusService struct {
	cfg     config.Config
	checkDB func(context.Context) error
	guard   pressure.Guard
	worker  WorkerReadiness
}

type WorkerReadiness interface {
	Ready(context.Context) (bool, map[string]string)
}

type WorkerHealth struct {
	mu            sync.Mutex
	healthy       bool
	lastHeartbeat time.Time
	lastError     string
}

func NewWorkerHealth() *WorkerHealth {
	return &WorkerHealth{healthy: true, lastHeartbeat: time.Now().UTC()}
}

func (h *WorkerHealth) MarkHeartbeat() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.healthy = true
	h.lastHeartbeat = time.Now().UTC()
	h.lastError = ""
}

func (h *WorkerHealth) MarkError(err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.healthy = false
	h.lastHeartbeat = time.Now().UTC()
	if err != nil {
		h.lastError = err.Error()
	}
}

func (h *WorkerHealth) Ready(context.Context) (bool, map[string]string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	status := "ok"
	if !h.healthy {
		status = "failed"
	}
	checks := map[string]string{"worker": status}
	if !h.lastHeartbeat.IsZero() {
		checks["worker_last_heartbeat"] = h.lastHeartbeat.Format(time.RFC3339)
	}
	if h.lastError != "" {
		checks["worker_last_error"] = h.lastError
	}
	return h.healthy, checks
}

func NewRuntimeStatusService(cfg config.Config, checkDB func(context.Context) error) *RuntimeStatusService {
	return &RuntimeStatusService{cfg: cfg, checkDB: checkDB}
}

func NewRuntimeStatusServiceWithGuard(cfg config.Config, checkDB func(context.Context) error, guard pressure.Guard) *RuntimeStatusService {
	service := NewRuntimeStatusService(cfg, checkDB)
	service.guard = guard
	return service
}

func NewRuntimeStatusServiceWithWorkerHealth(cfg config.Config, checkDB func(context.Context) error, worker WorkerReadiness) *RuntimeStatusService {
	service := NewRuntimeStatusService(cfg, checkDB)
	if !isNilWorkerReadiness(worker) {
		service.worker = worker
	}
	return service
}

func NewRuntimeStatusServiceWithGuardAndWorkerHealth(cfg config.Config, checkDB func(context.Context) error, guard pressure.Guard, worker WorkerReadiness) *RuntimeStatusService {
	service := NewRuntimeStatusServiceWithGuard(cfg, checkDB, guard)
	if !isNilWorkerReadiness(worker) {
		service.worker = worker
	}
	return service
}

func (s *RuntimeStatusService) Ready(ctx context.Context) (bool, map[string]string) {
	checks := map[string]string{"config": "ok"}
	if err := s.checkDB(ctx); err != nil {
		checks["database"] = "failed"
		return false, checks
	}
	checks["database"] = "ok"
	ready := true
	if !isNilWorkerReadiness(s.worker) {
		workerReady, workerChecks := s.worker.Ready(ctx)
		if !workerReady {
			ready = false
		}
		for key, value := range workerChecks {
			checks[key] = value
		}
	}
	return ready, checks
}

func isNilWorkerReadiness(worker WorkerReadiness) bool {
	if worker == nil {
		return true
	}
	value := reflect.ValueOf(worker)
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return value.IsNil()
	default:
		return false
	}
}

func (s *RuntimeStatusService) Diagnostics(ctx context.Context) map[string]any {
	ready, checks := s.Ready(ctx)
	diagnostics := map[string]any{
		"service": s.cfg.ServiceName,
		"version": s.cfg.Version,
		"listen":  s.cfg.HTTPAddr,
		"ready":   ready,
		"checks":  checks,
		"config":  s.cfg.SafeSummary(),
	}
	if s.guard != nil {
		diagnostics["pressure_guard"] = s.guard.Diagnostics()
	}
	return diagnostics
}
