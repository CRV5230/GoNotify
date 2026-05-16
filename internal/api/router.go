package api

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"gonotify/internal/config"
	"gonotify/internal/domain"
	"gonotify/internal/service"
)

type createWebhookRequest struct {
	TargetURL  string         `json:"target_url" binding:"required"`
	Payload    map[string]any `json:"payload" binding:"required"`
	MaxRetries int            `json:"max_retries"`
	DedupeKey  string         `json:"dedupe_key"`
}

type batchCreateWebhookRequest struct {
	Items []batchCreateWebhookItemRequest `json:"items" binding:"required"`
}

type batchCreateWebhookItemRequest struct {
	ClientID   string         `json:"client_id"`
	TargetURL  string         `json:"target_url"`
	Payload    map[string]any `json:"payload"`
	MaxRetries int            `json:"max_retries"`
	DedupeKey  string         `json:"dedupe_key"`
}

type createAppRequest struct {
	Name string `json:"name" binding:"required"`
}

type createAppKeyRequest struct {
	Name string `json:"name"`
}

type replayDeadLettersRequest struct {
	AppID string `json:"app_id"`
	Limit int    `json:"limit"`
}

type cleanupRequest struct {
	Before string `json:"before"`
	Limit  int    `json:"limit"`
}

type TaskService interface {
	CreateWebhook(ctx context.Context, input service.CreateWebhookInput) (domain.WebhookTask, error)
	BatchCreateWebhook(ctx context.Context, input service.BatchCreateWebhookInput) (service.BatchCreateWebhookResult, error)
	GetWebhook(ctx context.Context, id string) (domain.WebhookTask, error)
	ListWebhooksByApp(ctx context.Context, appID string, limit int) ([]domain.WebhookTask, error)
}

type DeliveryService interface {
	ListDeliveries(ctx context.Context, filter domain.DeliveryFilter) ([]domain.DeliverySummary, error)
	GetDelivery(ctx context.Context, id string) (domain.DeliveryDetail, error)
	RetryDelivery(ctx context.Context, id string) (domain.Delivery, error)
	ReplayDelivery(ctx context.Context, id string) (domain.Delivery, error)
	CancelDelivery(ctx context.Context, id string) (domain.Delivery, error)
	ReplayDeadLetters(ctx context.Context, appID string, limit int) (domain.ReplayDeadLettersResult, error)
}

type RuntimeStatusService interface {
	Ready(ctx context.Context) (bool, map[string]string)
	Diagnostics(ctx context.Context) map[string]any
}

type AppService interface {
	CreateApp(ctx context.Context, input service.CreateAppInput) (domain.App, error)
	ListApps(ctx context.Context, limit int) ([]domain.App, error)
	GetApp(ctx context.Context, id string) (domain.App, error)
	DisableApp(ctx context.Context, id string) (domain.App, error)
	EnableApp(ctx context.Context, id string) (domain.App, error)
	PauseAppDelivery(ctx context.Context, id string) (domain.App, error)
	ResumeAppDelivery(ctx context.Context, id string) (domain.App, error)
	CreateAppKey(ctx context.Context, input service.CreateAppKeyInput) (service.AppKeyWithToken, error)
	RotateAppKey(ctx context.Context, input service.CreateAppKeyInput) (service.AppKeyWithToken, error)
	ListAppKeys(ctx context.Context, appID string) ([]domain.AppKey, error)
	DisableAppKey(ctx context.Context, appID, keyID string) (domain.AppKey, error)
	AuthenticateAppKey(ctx context.Context, token string) (domain.App, domain.AppKey, error)
}

type AuditService interface {
	Record(ctx context.Context, input service.AuditInput) error
	List(ctx context.Context, filter domain.AuditLogFilter) ([]domain.AuditLog, error)
}

type OperationsService interface {
	Cleanup(ctx context.Context, input domain.CleanupInput) (domain.CleanupResult, error)
}

func NewRouter(cfg config.Config, taskService TaskService, deliveryService DeliveryService, runtimeStatus RuntimeStatusService, optionalServices ...any) *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	router := gin.New()
	router.Use(gin.Recovery())
	var appService AppService
	var auditService AuditService
	var operationsService OperationsService
	for _, optional := range optionalServices {
		switch svc := optional.(type) {
		case AppService:
			appService = svc
		case AuditService:
			auditService = svc
		case OperationsService:
			operationsService = svc
		}
	}

	router.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok", "service": cfg.ServiceName, "version": cfg.Version})
	})
	router.GET("/ready", func(c *gin.Context) {
		ready, checks := runtimeStatus.Ready(c.Request.Context())
		status := http.StatusOK
		if !ready {
			status = http.StatusServiceUnavailable
		}
		c.JSON(status, gin.H{"ready": ready, "checks": checks})
	})

	api := router.Group("/api/v1")
	api.POST("/webhooks", requireWebhookAuthorization(cfg.WebhookIngestToken, cfg.DefaultAppID, appService), withBodyLimit(cfg.PublicRequestBodyLimitBytes), func(c *gin.Context) {
		var req createWebhookRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
			return
		}
		task, err := taskService.CreateWebhook(c.Request.Context(), service.CreateWebhookInput{AppID: appIDFromContext(c, cfg.DefaultAppID), TargetURL: req.TargetURL, Payload: req.Payload, MaxRetries: req.MaxRetries, DedupeKey: req.DedupeKey})
		if err != nil {
			if errors.Is(err, service.ErrInvalidTargetURL) || errors.Is(err, service.ErrUnsafeTargetURL) || errors.Is(err, service.ErrBackpressure) || errors.Is(err, service.ErrInvalidDedupeKey) || errors.Is(err, service.ErrInvalidMaxRetries) {
				c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
			return
		}
		c.JSON(http.StatusCreated, gin.H{"task_id": task.ID, "app_id": task.AppID, "status": task.Status, "dedupe_key": task.DedupeKey})
	})
	api.POST("/webhooks/batch", requireWebhookAuthorization(cfg.WebhookIngestToken, cfg.DefaultAppID, appService), withBodyLimit(cfg.PublicRequestBodyLimitBytes), func(c *gin.Context) {
		var req batchCreateWebhookRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
			return
		}
		if len(req.Items) == 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "items must not be empty"})
			return
		}
		if cfg.BatchMaxItems > 0 && len(req.Items) > cfg.BatchMaxItems {
			c.JSON(http.StatusBadRequest, gin.H{"error": "too many batch items"})
			return
		}
		input := service.BatchCreateWebhookInput{AppID: appIDFromContext(c, cfg.DefaultAppID), Items: make([]service.BatchCreateWebhookItemInput, 0, len(req.Items))}
		for _, item := range req.Items {
			input.Items = append(input.Items, service.BatchCreateWebhookItemInput{ClientID: item.ClientID, TargetURL: item.TargetURL, Payload: item.Payload, MaxRetries: item.MaxRetries, DedupeKey: item.DedupeKey})
		}
		result, err := taskService.BatchCreateWebhook(c.Request.Context(), input)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
			return
		}
		c.JSON(http.StatusMultiStatus, result)
	})
	api.GET("/webhooks/:id", requireWebhookReadAuthorization(cfg.WebhookIngestToken, cfg.DefaultAppID, appService, cfg.OperatorToken), func(c *gin.Context) {
		task, err := taskService.GetWebhook(c.Request.Context(), c.Param("id"))
		if err != nil {
			if errors.Is(err, service.ErrTaskNotFound) {
				c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
			return
		}
		if !operatorFromContext(c) && task.AppID != appIDFromContext(c, cfg.DefaultAppID) {
			c.JSON(http.StatusNotFound, gin.H{"error": service.ErrTaskNotFound.Error()})
			return
		}
		c.JSON(http.StatusOK, task)
	})

	protected := api.Group("", requireOperatorToken(cfg.OperatorToken))
	protected.GET("/apps", func(c *gin.Context) {
		if appService == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "app service unavailable"})
			return
		}
		limit := queryLimit(c, 50)
		items, err := appService.ListApps(c.Request.Context(), limit)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"items": items})
	})
	protected.POST("/apps", func(c *gin.Context) {
		if appService == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "app service unavailable"})
			return
		}
		var req createAppRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
			return
		}
		app, err := appService.CreateApp(c.Request.Context(), service.CreateAppInput{Name: req.Name})
		if err != nil {
			if errors.Is(err, service.ErrInvalidAppInput) {
				c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
			return
		}
		if !recordAuditOrError(c, auditService, "app.create", "app", app.ID, app.ID, gin.H{"name": app.Name}) {
			return
		}
		c.JSON(http.StatusCreated, app)
	})
	protected.GET("/apps/:id", func(c *gin.Context) {
		if !requireAppService(c, appService) {
			return
		}
		item, err := appService.GetApp(c.Request.Context(), c.Param("id"))
		writeAppResult(c, item, err)
	})
	protected.POST("/apps/:id/actions/disable", func(c *gin.Context) {
		if !requireAppService(c, appService) {
			return
		}
		app, err := appService.DisableApp(c.Request.Context(), c.Param("id"))
		if writeAppResult(c, app, err) {
			recordAuditOrError(c, auditService, "app.disable", "app", app.ID, app.ID, nil)
		}
	})
	protected.POST("/apps/:id/actions/enable", func(c *gin.Context) {
		if !requireAppService(c, appService) {
			return
		}
		app, err := appService.EnableApp(c.Request.Context(), c.Param("id"))
		if writeAppResult(c, app, err) {
			recordAuditOrError(c, auditService, "app.enable", "app", app.ID, app.ID, nil)
		}
	})
	protected.POST("/apps/:id/actions/pause-delivery", func(c *gin.Context) {
		if !requireAppService(c, appService) {
			return
		}
		app, err := appService.PauseAppDelivery(c.Request.Context(), c.Param("id"))
		if writeAppResult(c, app, err) {
			recordAuditOrError(c, auditService, "app.pause_delivery", "app", app.ID, app.ID, nil)
		}
	})
	protected.POST("/apps/:id/actions/resume-delivery", func(c *gin.Context) {
		if !requireAppService(c, appService) {
			return
		}
		app, err := appService.ResumeAppDelivery(c.Request.Context(), c.Param("id"))
		if writeAppResult(c, app, err) {
			recordAuditOrError(c, auditService, "app.resume_delivery", "app", app.ID, app.ID, nil)
		}
	})
	protected.GET("/apps/:id/keys", func(c *gin.Context) {
		if !requireAppService(c, appService) {
			return
		}
		items, err := appService.ListAppKeys(c.Request.Context(), c.Param("id"))
		if err != nil {
			if errors.Is(err, service.ErrAppNotFound) {
				c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"items": items})
	})
	protected.POST("/apps/:id/keys", func(c *gin.Context) {
		if !requireAppService(c, appService) {
			return
		}
		var req createAppKeyRequest
		_ = c.ShouldBindJSON(&req)
		result, err := appService.CreateAppKey(c.Request.Context(), service.CreateAppKeyInput{AppID: c.Param("id"), Name: req.Name})
		if writeAppKeyWithTokenResult(c, result, err, http.StatusCreated) {
			recordAuditOrError(c, auditService, "app_key.create", "app_key", result.Key.ID, result.Key.AppID, gin.H{"token_prefix": result.Key.TokenPrefix})
		}
	})
	protected.POST("/apps/:id/keys/actions/rotate", func(c *gin.Context) {
		if !requireAppService(c, appService) {
			return
		}
		var req createAppKeyRequest
		_ = c.ShouldBindJSON(&req)
		result, err := appService.RotateAppKey(c.Request.Context(), service.CreateAppKeyInput{AppID: c.Param("id"), Name: req.Name})
		if writeAppKeyWithTokenResult(c, result, err, http.StatusCreated) {
			recordAuditOrError(c, auditService, "app_key.rotate", "app_key", result.Key.ID, result.Key.AppID, gin.H{"token_prefix": result.Key.TokenPrefix})
		}
	})
	protected.POST("/apps/:id/keys/:key_id/actions/disable", func(c *gin.Context) {
		if !requireAppService(c, appService) {
			return
		}
		key, err := appService.DisableAppKey(c.Request.Context(), c.Param("id"), c.Param("key_id"))
		if err != nil {
			if errors.Is(err, service.ErrAppNotFound) || errors.Is(err, service.ErrAppKeyNotFound) {
				c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
			return
		}
		if !recordAuditOrError(c, auditService, "app_key.disable", "app_key", key.ID, key.AppID, gin.H{"token_prefix": key.TokenPrefix}) {
			return
		}
		c.JSON(http.StatusOK, key)
	})
	protected.GET("/apps/:id/webhooks", func(c *gin.Context) {
		items, err := taskService.ListWebhooksByApp(c.Request.Context(), c.Param("id"), queryLimit(c, 50))
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"items": items})
	})
	protected.GET("/deliveries", func(c *gin.Context) {
		items, err := deliveryService.ListDeliveries(c.Request.Context(), domain.DeliveryFilter{AppID: c.Query("app_id"), State: c.Query("state"), TaskID: c.Query("task_id"), Limit: queryLimit(c, 50)})
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"items": items})
	})
	protected.GET("/deliveries/:id", func(c *gin.Context) {
		detail, err := deliveryService.GetDelivery(c.Request.Context(), c.Param("id"))
		if err != nil {
			if errors.Is(err, service.ErrDeliveryNotFound) {
				c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
			return
		}
		c.JSON(http.StatusOK, detail)
	})
	protected.GET("/dead-letters", func(c *gin.Context) {
		items, err := deliveryService.ListDeliveries(c.Request.Context(), domain.DeliveryFilter{AppID: c.Query("app_id"), State: domain.DeliveryStateDeadLetter, Limit: 50})
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"items": items})
	})
	protected.POST("/dead-letters/actions/replay", func(c *gin.Context) {
		var req replayDeadLettersRequest
		_ = c.ShouldBindJSON(&req)
		result, err := deliveryService.ReplayDeadLetters(c.Request.Context(), req.AppID, normalizeLimit(req.Limit, 50))
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
			return
		}
		if !recordAuditOrError(c, auditService, "dead_letters.batch_replay", "dead_letter", "batch", req.AppID, gin.H{"count": result.Replayed, "failed": result.Failed}) {
			return
		}
		c.JSON(http.StatusOK, gin.H{"items": result.Items, "count": result.Replayed, "failed": result.Failed})
	})
	action := func(auditAction string, fn func(context.Context, string) (domain.Delivery, error)) gin.HandlerFunc {
		return func(c *gin.Context) {
			delivery, err := fn(c.Request.Context(), c.Param("id"))
			if err != nil {
				switch {
				case errors.Is(err, service.ErrDeliveryNotFound):
					c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
				case errors.Is(err, service.ErrDeliveryConflict), errors.Is(err, service.ErrDeliveryDuplicateSuppressed):
					c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
				default:
					c.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
				}
				return
			}
			if !recordAuditOrError(c, auditService, auditAction, "delivery", delivery.ID, delivery.AppID, gin.H{"state": delivery.State}) {
				return
			}
			c.JSON(http.StatusOK, delivery)
		}
	}
	protected.POST("/deliveries/:id/actions/retry", action("delivery.retry", deliveryService.RetryDelivery))
	protected.POST("/deliveries/:id/actions/replay", action("delivery.replay", deliveryService.ReplayDelivery))
	protected.POST("/deliveries/:id/actions/cancel", action("delivery.cancel", deliveryService.CancelDelivery))
	protected.POST("/admin/cleanup/dry-run", func(c *gin.Context) {
		runCleanup(c, operationsService, auditService, true)
	})
	protected.POST("/admin/cleanup/execute", func(c *gin.Context) {
		runCleanup(c, operationsService, auditService, false)
	})
	protected.GET("/audit-logs", func(c *gin.Context) {
		if auditService == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "audit service unavailable"})
			return
		}
		items, err := auditService.List(c.Request.Context(), domain.AuditLogFilter{AppID: c.Query("app_id"), Action: c.Query("action"), ResourceType: c.Query("resource_type"), Limit: queryLimit(c, 50)})
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"items": items})
	})
	admin := router.Group("/admin/v1", requireOperatorToken(cfg.OperatorToken))
	admin.GET("/diagnostics/runtime", func(c *gin.Context) {
		c.JSON(http.StatusOK, runtimeStatus.Diagnostics(c.Request.Context()))
	})
	return router
}

const appIDContextKey = "gonotify.app_id"
const operatorContextKey = "gonotify.operator"

func requireWebhookAuthorization(ingestToken, defaultAppID string, appService AppService) gin.HandlerFunc {
	return func(c *gin.Context) {
		if token := c.GetHeader("X-GoNotify-Ingest-Token"); token != "" {
			if secureTokenEqual(token, ingestToken) {
				c.Set(appIDContextKey, defaultAppID)
				c.Next()
				return
			}
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "webhook ingest authorization required"})
			return
		}
		if appKey := c.GetHeader("X-GoNotify-App-Key"); appKey != "" {
			authenticateWebhookAppKey(c, appService, appKey)
			return
		}
		if hasBearerToken(c.GetHeader("Authorization")) {
			token := c.GetHeader("Authorization")[7:]
			if secureTokenEqual(token, ingestToken) {
				c.Set(appIDContextKey, defaultAppID)
				c.Next()
				return
			}
			authenticateWebhookAppKey(c, appService, token)
			return
		}
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "webhook app key or ingest authorization required"})
	}
}

func requireWebhookReadAuthorization(ingestToken, defaultAppID string, appService AppService, operatorToken string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if token := c.GetHeader("X-GoNotify-Operator-Token"); token != "" && secureTokenEqual(token, operatorToken) {
			c.Set(operatorContextKey, true)
			c.Next()
			return
		}
		if hasBearerToken(c.GetHeader("Authorization")) {
			token := c.GetHeader("Authorization")[7:]
			if secureTokenEqual(token, operatorToken) {
				c.Set(operatorContextKey, true)
				c.Next()
				return
			}
			if secureTokenEqual(token, ingestToken) {
				c.Set(appIDContextKey, defaultAppID)
				c.Next()
				return
			}
			authenticateWebhookAppKey(c, appService, token)
			return
		}
		if token := c.GetHeader("X-GoNotify-Ingest-Token"); token != "" {
			if secureTokenEqual(token, ingestToken) {
				c.Set(appIDContextKey, defaultAppID)
				c.Next()
				return
			}
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "webhook read authorization required"})
			return
		}
		if appKey := c.GetHeader("X-GoNotify-App-Key"); appKey != "" {
			authenticateWebhookAppKey(c, appService, appKey)
			return
		}
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "webhook read authorization required"})
	}
}

func authenticateWebhookAppKey(c *gin.Context, appService AppService, token string) {
	if appService == nil {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "webhook app key authorization unavailable"})
		return
	}
	app, _, err := appService.AuthenticateAppKey(c.Request.Context(), token)
	if err != nil {
		status := http.StatusUnauthorized
		if errors.Is(err, service.ErrAppDisabled) {
			status = http.StatusForbidden
		}
		c.AbortWithStatusJSON(status, gin.H{"error": err.Error()})
		return
	}
	c.Set(appIDContextKey, app.ID)
	c.Next()
}

func operatorFromContext(c *gin.Context) bool {
	value, ok := c.Get(operatorContextKey)
	if !ok {
		return false
	}
	operator, _ := value.(bool)
	return operator
}

func appIDFromContext(c *gin.Context, fallback string) string {
	if value, ok := c.Get(appIDContextKey); ok {
		if appID, ok := value.(string); ok && appID != "" {
			return appID
		}
	}
	return fallback
}

func queryLimit(c *gin.Context, fallback int) int {
	limit := fallback
	if raw := c.Query("limit"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			limit = parsed
		}
	}
	return limit
}

func normalizeLimit(value, fallback int) int {
	if value > 0 {
		return value
	}
	return fallback
}

func runCleanup(c *gin.Context, operationsService OperationsService, auditService AuditService, dryRun bool) {
	if operationsService == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "operations service unavailable"})
		return
	}
	var req cleanupRequest
	_ = c.ShouldBindJSON(&req)
	cutoff := time.Now().UTC().Add(-30 * 24 * time.Hour)
	if req.Before != "" {
		parsed, err := time.Parse(time.RFC3339, req.Before)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "before must be RFC3339"})
			return
		}
		cutoff = parsed.UTC()
	}
	result, err := operationsService.Cleanup(c.Request.Context(), domain.CleanupInput{Cutoff: cutoff, DryRun: dryRun, Limit: normalizeLimit(req.Limit, 100)})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}
	action := "cleanup.dry_run"
	if !dryRun {
		action = "cleanup.execute"
	}
	if !recordAuditOrError(c, auditService, action, "cleanup", "retention", "", gin.H{"dry_run": dryRun, "terminal_candidates": result.TerminalCandidates}) {
		return
	}
	c.JSON(http.StatusOK, result)
}

func recordAuditOrError(c *gin.Context, auditService AuditService, action, resourceType, resourceID, appID string, details map[string]any) bool {
	if auditService == nil {
		return true
	}
	if err := auditService.Record(c.Request.Context(), service.AuditInput{Actor: "operator", Action: action, ResourceType: resourceType, ResourceID: resourceID, AppID: appID, Details: details}); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "audit log write failed"})
		return false
	}
	return true
}

func requireAppService(c *gin.Context, appService AppService) bool {
	if appService == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "app service unavailable"})
		return false
	}
	return true
}

func writeAppResult(c *gin.Context, app domain.App, err error) bool {
	if err != nil {
		if errors.Is(err, service.ErrAppNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
			return false
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return false
	}
	c.JSON(http.StatusOK, app)
	return true
}

func writeAppKeyWithTokenResult(c *gin.Context, result service.AppKeyWithToken, err error, successStatus int) bool {
	if err != nil {
		switch {
		case errors.Is(err, service.ErrAppNotFound):
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		case errors.Is(err, service.ErrAppDisabled):
			c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		}
		return false
	}
	c.JSON(successStatus, result)
	return true
}

func requireOperatorToken(expected string) gin.HandlerFunc {
	return func(c *gin.Context) {
		token := c.GetHeader("X-GoNotify-Operator-Token")
		if token == "" && hasBearerToken(c.GetHeader("Authorization")) {
			token = c.GetHeader("Authorization")[7:]
		}
		if token == "" || !secureTokenEqual(token, expected) {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "operator authorization required"})
			return
		}
		c.Next()
	}
}

func hasBearerToken(header string) bool {
	return len(header) > 7 && header[:7] == "Bearer "
}

func secureTokenEqual(actual, expected string) bool {
	if actual == "" || expected == "" {
		return false
	}
	actualHash := sha256.Sum256([]byte(actual))
	expectedHash := sha256.Sum256([]byte(expected))
	return subtle.ConstantTimeCompare(actualHash[:], expectedHash[:]) == 1
}

func withBodyLimit(limit int64) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limit)
		c.Next()
	}
}
