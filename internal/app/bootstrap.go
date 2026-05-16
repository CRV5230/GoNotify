package app

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"time"

	_ "github.com/go-sql-driver/mysql"

	"gonotify/internal/api"
	"gonotify/internal/config"
	"gonotify/internal/domain"
	"gonotify/internal/pressure"
	"gonotify/internal/repository"
	"gonotify/internal/service"
	"gonotify/internal/worker"
	"gonotify/migrations"
)

type Runtime struct {
	Config config.Config
	DB     *sql.DB
	Server *http.Server
	Poller *worker.OutboxPoller
	Guard  pressure.Guard
	Worker *WorkerHealth
}

func BuildRuntime(ctx context.Context, cfg config.Config) (*Runtime, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	db, err := openMySQL(cfg)
	if err != nil {
		return nil, fmt.Errorf("open mysql: %w", err)
	}
	startupCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := db.PingContext(startupCtx); err != nil {
		return nil, closeDBWithCause(db, fmt.Errorf("ping mysql: %w", err))
	}
	repo := repository.NewMySQLTaskRepository(db)
	if cfg.AutoMigrate {
		if err := migrations.Apply(startupCtx, db); err != nil {
			return nil, closeDBWithCause(db, fmt.Errorf("apply migrations: %w", err))
		}
	}
	now := time.Now().UTC()
	if cfg.EnsureDefaultApp {
		if err := repo.EnsureApp(startupCtx, domain.App{ID: cfg.DefaultAppID, Name: cfg.DefaultAppName, CreatedAt: now, UpdatedAt: now}); err != nil {
			return nil, closeDBWithCause(db, fmt.Errorf("ensure default app: %w", err))
		}
	}
	guard := buildPressureGuard(startupCtx, cfg)
	targetPolicy := service.NewTargetPolicy(service.TargetPolicyConfig{AllowPrivateTargets: cfg.AllowPrivateTargets})
	taskService := service.NewTaskServiceWithDefaultApp(repo, service.NewRandomIDGenerator("task"), service.NewRandomIDGenerator("outbox"), service.NewRandomIDGenerator("delivery"), cfg.DefaultAppID, targetPolicy).WithMaxRetriesLimit(cfg.MaxRetries)
	taskService.WithPressureGuard(guard, service.PressureConfig{IngressLimit: cfg.IngressRateLimit, HotKeyLimit: cfg.HotspotRateLimit, Window: cfg.PressureWindow, DedupeReservationTTL: cfg.DedupeReservationTTL})
	deliveryService := service.NewDeliveryService(repo)
	appService := service.NewAppService(repo)
	auditService := service.NewAuditService(repo)
	operationsService := service.NewOperationsService(repo)
	var workerHealth *WorkerHealth
	if cfg.RunsWorker() {
		workerHealth = NewWorkerHealth()
	}
	statusService := NewRuntimeStatusServiceWithGuardAndWorkerHealth(cfg, func(ctx context.Context) error { return db.PingContext(ctx) }, guard, workerHealth)
	var server *http.Server
	if cfg.RunsHTTP() {
		router := api.NewRouter(cfg, taskService, deliveryService, statusService, appService, auditService, operationsService)
		server = NewHTTPServer(cfg, router)
	}
	var poller *worker.OutboxPoller
	if cfg.RunsWorker() {
		poller = worker.NewOutboxPollerWithGuard(repo, worker.NewHTTPDispatcher(cfg.DeliveryTimeout, targetPolicy), worker.PollerConfig{WorkerID: "worker-main", PollInterval: cfg.OutboxPollInterval, BatchSize: cfg.OutboxBatchSize, DeliveryTimeout: cfg.DeliveryTimeout, RetryBaseInterval: cfg.RetryBaseInterval, RetryMaxInterval: cfg.RetryMaxInterval, StaleClaimTimeout: cfg.StaleClaimTimeout, WorkerConcurrency: cfg.WorkerConcurrency, GlobalConcurrency: cfg.DispatchGlobalConcurrency, TargetConcurrency: cfg.DispatchTargetConcurrency, Heartbeat: workerHealth.MarkHeartbeat, ErrorHandler: workerHealth.MarkError}, guard)
	}
	return &Runtime{Config: cfg, DB: db, Server: server, Poller: poller, Guard: guard, Worker: workerHealth}, nil
}

func buildPressureGuard(ctx context.Context, cfg config.Config) pressure.Guard {
	redisGuard := pressure.NewRedisGuard(pressure.RedisConfig{Addr: cfg.RedisAddr, Password: cfg.RedisPassword, DB: cfg.RedisDB, Timeout: cfg.RedisTimeout, Prefix: "gonotify"})
	if err := redisGuard.Ping(ctx); err == nil {
		return redisGuard
	}
	return pressure.NewLocalGuard()
}

func openMySQL(cfg config.Config) (*sql.DB, error) {
	db, err := sql.Open("mysql", cfg.MySQLDSN)
	if err != nil {
		return nil, err
	}
	db.SetConnMaxLifetime(cfg.DBConnMaxLifetime)
	db.SetMaxOpenConns(cfg.DBMaxOpenConns)
	db.SetMaxIdleConns(cfg.DBMaxIdleConns)
	return db, nil
}

func closeDBWithCause(db *sql.DB, cause error) error {
	if closeErr := db.Close(); closeErr != nil {
		return fmt.Errorf("%w; close mysql: %v", cause, closeErr)
	}
	return cause
}
