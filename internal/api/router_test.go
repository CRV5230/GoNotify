package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"gonotify/internal/config"
	"gonotify/internal/domain"
	"gonotify/internal/repository"
	"gonotify/internal/service"
)

type fakeRuntimeStatus struct {
	ready  bool
	checks map[string]string
	diag   map[string]any
}

func (f fakeRuntimeStatus) Ready(context.Context) (bool, map[string]string) { return f.ready, f.checks }
func (f fakeRuntimeStatus) Diagnostics(context.Context) map[string]any      { return f.diag }

func newTestRouter() (*gin.Engine, *repository.MemoryTaskRepository) {
	repo := repository.NewMemoryTaskRepository()
	taskService := service.NewTaskServiceWithDefaultApp(repo, service.SequenceIDGenerator("task_test_create", "task_test_get"), service.SequenceIDGenerator("outbox_test_create", "outbox_test_get"), service.SequenceIDGenerator("delivery_test_create", "delivery_test_get"), domain.DefaultAppID, service.NewTargetPolicy(service.TargetPolicyConfig{}))
	deliveryService := service.NewDeliveryService(repo)
	cfg := config.Config{ServiceName: "gonotify", Version: "dev", OperatorToken: "test-token", WebhookIngestToken: "ingest-token", PublicRequestBodyLimitBytes: 1024}
	status := fakeRuntimeStatus{ready: true, checks: map[string]string{"database": "ok"}, diag: map[string]any{"service": "gonotify", "config": map[string]any{"operator_token_configured": true}}}
	return NewRouter(cfg, taskService, deliveryService, status), repo
}

func withOperatorToken(req *http.Request) {
	req.Header.Set("X-GoNotify-Operator-Token", "test-token")
}

func withIngestToken(req *http.Request) {
	req.Header.Set("X-GoNotify-Ingest-Token", "ingest-token")
}

func TestNewRouterServesHealth(t *testing.T) {
	router, _ := newTestRouter()
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", rec.Code)
	}
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("expected valid json response, got error: %v", err)
	}
	if body["status"] != "ok" || body["service"] != "gonotify" || body["version"] != "dev" {
		t.Fatalf("unexpected health body: %#v", body)
	}
}

func TestReadyReportsReadiness(t *testing.T) {
	router, _ := newTestRouter()
	req := httptest.NewRequest(http.MethodGet, "/ready", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "database") {
		t.Fatalf("expected readiness checks in body, got %s", rec.Body.String())
	}
}

func TestCreateWebhookReturnsCreatedTask(t *testing.T) {
	router, _ := newTestRouter()
	body := []byte(`{"target_url":"https://example.com/callback","payload":{"order_id":"1001"},"max_retries":5}`)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	withIngestToken(req)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected status 201, got %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestBatchCreateWebhookReturnsPerItemResults(t *testing.T) {
	router, _ := newTestRouter()
	body := []byte(`{"items":[{"client_id":"ok","target_url":"https://example.com/callback","payload":{"order_id":"1001"},"dedupe_key":"order-1001"},{"client_id":"bad","target_url":"not-a-url","payload":{"order_id":"1002"},"dedupe_key":"order-1002"},{"client_id":"dup","target_url":"https://example.com/callback","payload":{"order_id":"1001"},"dedupe_key":"order-1001"}]}`)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/batch", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	withIngestToken(req)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusMultiStatus {
		t.Fatalf("expected status 207, got %d body=%s", rec.Code, rec.Body.String())
	}
	var bodyMap struct {
		Items []struct {
			ClientID string `json:"client_id"`
			Status   string `json:"status"`
			TaskID   string `json:"task_id"`
			Error    string `json:"error"`
		} `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &bodyMap); err != nil {
		t.Fatalf("expected valid json response, got error: %v", err)
	}
	if len(bodyMap.Items) != 3 {
		t.Fatalf("expected 3 item results, got %#v", bodyMap.Items)
	}
	if bodyMap.Items[0].Status != "created" || bodyMap.Items[1].Status != "rejected" || bodyMap.Items[2].Status != "duplicate" {
		t.Fatalf("unexpected batch item statuses: %#v", bodyMap.Items)
	}
	if bodyMap.Items[2].TaskID != bodyMap.Items[0].TaskID {
		t.Fatalf("expected duplicate item to point at first task, got %#v", bodyMap.Items)
	}
}

func TestBatchCreateWebhookRejectsItemMissingPayload(t *testing.T) {
	router, _ := newTestRouter()
	body := []byte(`{"items":[{"client_id":"missing-payload","target_url":"https://example.com/callback","dedupe_key":"order-missing"}]}`)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/batch", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	withIngestToken(req)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusMultiStatus {
		t.Fatalf("expected status 207 with per-item rejection, got %d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"status":"rejected"`) || !strings.Contains(rec.Body.String(), "payload is required") {
		t.Fatalf("expected missing payload to be rejected per item, body=%s", rec.Body.String())
	}
}

func TestCreateWebhookRequiresIngestToken(t *testing.T) {
	router, _ := newTestRouter()
	body := []byte(`{"target_url":"https://example.com/callback","payload":{"order_id":"1001"}}`)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected status 401, got %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestGetWebhookRequiresAuthAndAppOwnership(t *testing.T) {
	repo := repository.NewMemoryTaskRepository()
	tokens := []string{"gnk_owner_token", "gnk_other_token"}
	appService := service.NewAppService(repo).WithGenerators(service.SequenceIDGenerator("app_owner", "app_other"), service.SequenceIDGenerator("key_owner", "key_other"), func() (string, error) {
		value := tokens[0]
		tokens = tokens[1:]
		return value, nil
	})
	owner, err := appService.CreateApp(context.Background(), service.CreateAppInput{Name: "Owner"})
	if err != nil {
		t.Fatalf("CreateApp owner error = %v", err)
	}
	other, err := appService.CreateApp(context.Background(), service.CreateAppInput{Name: "Other"})
	if err != nil {
		t.Fatalf("CreateApp other error = %v", err)
	}
	ownerKey, err := appService.CreateAppKey(context.Background(), service.CreateAppKeyInput{AppID: owner.ID, Name: "owner"})
	if err != nil {
		t.Fatalf("CreateAppKey owner error = %v", err)
	}
	otherKey, err := appService.CreateAppKey(context.Background(), service.CreateAppKeyInput{AppID: other.ID, Name: "other"})
	if err != nil {
		t.Fatalf("CreateAppKey other error = %v", err)
	}
	taskService := service.NewTaskServiceWithDefaultApp(repo, service.StaticIDGenerator("task_owner"), service.StaticIDGenerator("outbox_owner"), service.StaticIDGenerator("delivery_owner"), domain.DefaultAppID, service.NewTargetPolicy(service.TargetPolicyConfig{}))
	if _, err := taskService.CreateWebhook(context.Background(), service.CreateWebhookInput{AppID: owner.ID, TargetURL: "https://example.com/callback", Payload: map[string]any{"secret": "payload"}}); err != nil {
		t.Fatalf("CreateWebhook owner error = %v", err)
	}
	deliveryService := service.NewDeliveryService(repo)
	router := NewRouter(config.Config{ServiceName: "gonotify", Version: "dev", OperatorToken: "test-token", WebhookIngestToken: "ingest-token", DefaultAppID: domain.DefaultAppID, PublicRequestBodyLimitBytes: 1024}, taskService, deliveryService, fakeRuntimeStatus{ready: true, checks: map[string]string{"database": "ok"}}, appService)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/webhooks/task_owner", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected unauthenticated get 401, got %d body=%s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/webhooks/task_owner", nil)
	req.Header.Set("X-GoNotify-App-Key", otherKey.Token)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected other app get 404, got %d body=%s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/webhooks/task_owner", nil)
	req.Header.Set("X-GoNotify-App-Key", ownerKey.Token)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"id":"task_owner"`) {
		t.Fatalf("expected owner app get 200, got %d body=%s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/webhooks/task_owner", nil)
	withOperatorToken(req)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"id":"task_owner"`) {
		t.Fatalf("expected operator get 200, got %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestCreateWebhookRejectsTooLargeBody(t *testing.T) {
	router, _ := newTestRouter()
	body := []byte(`{"target_url":"https://example.com/callback","payload":{"blob":"` + strings.Repeat("x", 3000) + `"}}`)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	withIngestToken(req)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status 400 for oversized body, got %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestCreateWebhookRejectsUnsafeTarget(t *testing.T) {
	router, _ := newTestRouter()
	body := []byte(`{"target_url":"http://127.0.0.1:8080/callback","payload":{"order_id":"1001"}}`)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	withIngestToken(req)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status 400, got %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestProtectedDeliveryEndpointsRequireToken(t *testing.T) {
	router, _ := newTestRouter()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/deliveries", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected status 401, got %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestProtectedDiagnosticsRequireToken(t *testing.T) {
	router, _ := newTestRouter()
	req := httptest.NewRequest(http.MethodGet, "/admin/v1/diagnostics/runtime", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected status 401, got %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestAuthorizedDiagnosticsReturnsBoundedData(t *testing.T) {
	router, _ := newTestRouter()
	req := httptest.NewRequest(http.MethodGet, "/admin/v1/diagnostics/runtime", nil)
	withOperatorToken(req)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d body=%s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "secret") {
		t.Fatalf("expected bounded diagnostics, got %s", rec.Body.String())
	}
}

func TestDeliveryEndpointsListDetailAndRetry(t *testing.T) {
	repo := repository.NewMemoryTaskRepository()
	now := time.Date(2026, 5, 15, 1, 0, 0, 0, time.UTC)
	_ = repo.Create(context.Background(), domain.WebhookTask{ID: "task_delivery", AppID: domain.DefaultAppID, TargetURL: "https://example.com/callback", Payload: map[string]any{"order_id": "1001"}, Status: domain.StatusDeadLetter, MaxRetries: 3, RetryCount: 3, CreatedAt: now, UpdatedAt: now, LastError: "terminal"}, domain.OutboxEvent{ID: "outbox_delivery", AppID: domain.DefaultAppID, TaskID: "task_delivery", Topic: domain.OutboxTopicWebhookDispatch, Status: domain.OutboxStatusFailed, LastError: "terminal", CreatedAt: now, UpdatedAt: now}, domain.Delivery{ID: "delivery_dead", AppID: domain.DefaultAppID, TaskID: "task_delivery", OutboxID: "outbox_delivery", ChannelType: domain.ChannelTypeWebhook, State: domain.DeliveryStateDeadLetter, IdempotencyKey: "task_delivery", AttemptCount: 3, MaxAttempts: 3, LastError: "terminal", LastFailureClass: domain.FailureClassTerminal, NextAttemptAt: now, DeadLetteredAt: &now, CreatedAt: now, UpdatedAt: now})
	deliveryService := service.NewDeliveryService(repo)
	taskService := service.NewTaskServiceWithDefaultApp(repo, service.StaticIDGenerator("task_unused"), service.StaticIDGenerator("outbox_unused"), service.StaticIDGenerator("delivery_unused"), domain.DefaultAppID, service.NewTargetPolicy(service.TargetPolicyConfig{}))
	router := NewRouter(config.Config{ServiceName: "gonotify", Version: "dev", OperatorToken: "test-token", WebhookIngestToken: "ingest-token", PublicRequestBodyLimitBytes: 1024}, taskService, deliveryService, fakeRuntimeStatus{ready: true, checks: map[string]string{"database": "ok"}, diag: map[string]any{"service": "gonotify"}})

	listReq := httptest.NewRequest(http.MethodGet, "/api/v1/dead-letters", nil)
	withOperatorToken(listReq)
	listRec := httptest.NewRecorder()
	router.ServeHTTP(listRec, listReq)
	if listRec.Code != http.StatusOK {
		t.Fatalf("expected dead-letter list status 200, got %d body=%s", listRec.Code, listRec.Body.String())
	}

	detailReq := httptest.NewRequest(http.MethodGet, "/api/v1/deliveries/delivery_dead", nil)
	withOperatorToken(detailReq)
	detailRec := httptest.NewRecorder()
	router.ServeHTTP(detailRec, detailReq)
	if detailRec.Code != http.StatusOK {
		t.Fatalf("expected delivery detail 200, got %d body=%s", detailRec.Code, detailRec.Body.String())
	}

	retryReq := httptest.NewRequest(http.MethodPost, "/api/v1/deliveries/delivery_dead/actions/retry", nil)
	withOperatorToken(retryReq)
	retryRec := httptest.NewRecorder()
	router.ServeHTTP(retryRec, retryReq)
	if retryRec.Code != http.StatusOK {
		t.Fatalf("expected retry action 200, got %d body=%s", retryRec.Code, retryRec.Body.String())
	}
}

func TestDeliveryRetrySuppressesSucceededReplay(t *testing.T) {
	repo := repository.NewMemoryTaskRepository()
	now := time.Date(2026, 5, 15, 2, 0, 0, 0, time.UTC)
	_ = repo.Create(context.Background(), domain.WebhookTask{ID: "task_succeeded", AppID: domain.DefaultAppID, TargetURL: "https://example.com/callback", Payload: map[string]any{"order_id": "1002"}, Status: domain.StatusSucceeded, MaxRetries: 3, RetryCount: 1, CreatedAt: now, UpdatedAt: now}, domain.OutboxEvent{ID: "outbox_succeeded", AppID: domain.DefaultAppID, TaskID: "task_succeeded", Topic: domain.OutboxTopicWebhookDispatch, Status: domain.OutboxStatusCompleted, CreatedAt: now, UpdatedAt: now, CompletedAt: &now}, domain.Delivery{ID: "delivery_succeeded", AppID: domain.DefaultAppID, TaskID: "task_succeeded", OutboxID: "outbox_succeeded", ChannelType: domain.ChannelTypeWebhook, State: domain.DeliveryStateSucceeded, IdempotencyKey: "task_succeeded", AttemptCount: 2, MaxAttempts: 4, NextAttemptAt: now, SucceededAt: &now, CreatedAt: now, UpdatedAt: now})
	deliveryService := service.NewDeliveryService(repo)
	taskService := service.NewTaskServiceWithDefaultApp(repo, service.StaticIDGenerator("task_unused"), service.StaticIDGenerator("outbox_unused"), service.StaticIDGenerator("delivery_unused"), domain.DefaultAppID, service.NewTargetPolicy(service.TargetPolicyConfig{}))
	router := NewRouter(config.Config{ServiceName: "gonotify", Version: "dev", OperatorToken: "test-token", WebhookIngestToken: "ingest-token", PublicRequestBodyLimitBytes: 1024}, taskService, deliveryService, fakeRuntimeStatus{ready: true, checks: map[string]string{"database": "ok"}, diag: map[string]any{"service": "gonotify"}})

	req := httptest.NewRequest(http.MethodPost, "/api/v1/deliveries/delivery_succeeded/actions/retry", nil)
	withOperatorToken(req)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected status 409, got %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestWebhookCreateAcceptsAppKeyAndRejectsDisabledApp(t *testing.T) {
	repo := repository.NewMemoryTaskRepository()
	appService := service.NewAppService(repo).WithGenerators(service.StaticIDGenerator("app_api_key"), service.StaticIDGenerator("key_api_key"), func() (string, error) { return "gnk_api_key_token", nil })
	app, err := appService.CreateApp(context.Background(), service.CreateAppInput{Name: "API Key App"})
	if err != nil {
		t.Fatalf("CreateApp() error = %v", err)
	}
	key, err := appService.CreateAppKey(context.Background(), service.CreateAppKeyInput{AppID: app.ID, Name: "primary"})
	if err != nil {
		t.Fatalf("CreateAppKey() error = %v", err)
	}
	taskService := service.NewTaskServiceWithDefaultApp(repo, service.StaticIDGenerator("task_app_key"), service.StaticIDGenerator("outbox_app_key"), service.StaticIDGenerator("delivery_app_key"), domain.DefaultAppID, service.NewTargetPolicy(service.TargetPolicyConfig{}))
	deliveryService := service.NewDeliveryService(repo)
	router := NewRouter(config.Config{ServiceName: "gonotify", Version: "dev", OperatorToken: "test-token", WebhookIngestToken: "ingest-token", DefaultAppID: domain.DefaultAppID, PublicRequestBodyLimitBytes: 1024}, taskService, deliveryService, fakeRuntimeStatus{ready: true, checks: map[string]string{"database": "ok"}}, appService)

	body := []byte(`{"target_url":"https://example.com/callback","payload":{"order_id":"1001"}}`)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-GoNotify-App-Key", key.Token)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected app-key create 201, got %d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"app_id":"app_api_key"`) {
		t.Fatalf("expected created task to use authenticated app id, body=%s", rec.Body.String())
	}
	if _, err := appService.DisableApp(context.Background(), app.ID); err != nil {
		t.Fatalf("DisableApp() error = %v", err)
	}
	req = httptest.NewRequest(http.MethodPost, "/api/v1/webhooks", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-GoNotify-App-Key", key.Token)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected disabled app create 403, got %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestOperatorAppKeyRoutesDoNotLeakTokensAndRotateKeys(t *testing.T) {
	repo := repository.NewMemoryTaskRepository()
	tokens := []string{"gnk_api_old_token", "gnk_api_new_token"}
	appService := service.NewAppService(repo).WithGenerators(service.StaticIDGenerator("app_routes"), service.SequenceIDGenerator("key_old", "key_new"), func() (string, error) {
		value := tokens[0]
		tokens = tokens[1:]
		return value, nil
	})
	taskService := service.NewTaskServiceWithDefaultApp(repo, service.StaticIDGenerator("task_routes"), service.StaticIDGenerator("outbox_routes"), service.StaticIDGenerator("delivery_routes"), domain.DefaultAppID, service.NewTargetPolicy(service.TargetPolicyConfig{}))
	deliveryService := service.NewDeliveryService(repo)
	router := NewRouter(config.Config{ServiceName: "gonotify", Version: "dev", OperatorToken: "test-token", WebhookIngestToken: "ingest-token", DefaultAppID: domain.DefaultAppID, PublicRequestBodyLimitBytes: 1024}, taskService, deliveryService, fakeRuntimeStatus{ready: true, checks: map[string]string{"database": "ok"}}, appService)

	createReq := httptest.NewRequest(http.MethodPost, "/api/v1/apps", bytes.NewReader([]byte(`{"name":"Route App"}`)))
	createReq.Header.Set("Content-Type", "application/json")
	withOperatorToken(createReq)
	createRec := httptest.NewRecorder()
	router.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("expected app create 201, got %d body=%s", createRec.Code, createRec.Body.String())
	}

	keyReq := httptest.NewRequest(http.MethodPost, "/api/v1/apps/app_routes/keys", bytes.NewReader([]byte(`{"name":"primary"}`)))
	keyReq.Header.Set("Content-Type", "application/json")
	withOperatorToken(keyReq)
	keyRec := httptest.NewRecorder()
	router.ServeHTTP(keyRec, keyReq)
	if keyRec.Code != http.StatusCreated || !strings.Contains(keyRec.Body.String(), "gnk_api_old_token") {
		t.Fatalf("expected key create with one-time token, got %d body=%s", keyRec.Code, keyRec.Body.String())
	}

	listReq := httptest.NewRequest(http.MethodGet, "/api/v1/apps/app_routes/keys", nil)
	withOperatorToken(listReq)
	listRec := httptest.NewRecorder()
	router.ServeHTTP(listRec, listReq)
	if listRec.Code != http.StatusOK {
		t.Fatalf("expected key list 200, got %d body=%s", listRec.Code, listRec.Body.String())
	}
	if strings.Contains(listRec.Body.String(), "gnk_api_old_token") || strings.Contains(listRec.Body.String(), "token_hash") {
		t.Fatalf("expected key list to hide secret material, body=%s", listRec.Body.String())
	}

	rotateReq := httptest.NewRequest(http.MethodPost, "/api/v1/apps/app_routes/keys/actions/rotate", bytes.NewReader([]byte(`{"name":"rotated"}`)))
	rotateReq.Header.Set("Content-Type", "application/json")
	withOperatorToken(rotateReq)
	rotateRec := httptest.NewRecorder()
	router.ServeHTTP(rotateRec, rotateReq)
	if rotateRec.Code != http.StatusCreated || !strings.Contains(rotateRec.Body.String(), "gnk_api_new_token") {
		t.Fatalf("expected rotate 201 with new one-time token, got %d body=%s", rotateRec.Code, rotateRec.Body.String())
	}

	oldReq := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks", bytes.NewReader([]byte(`{"target_url":"https://example.com/callback","payload":{"id":"old"}}`)))
	oldReq.Header.Set("Content-Type", "application/json")
	oldReq.Header.Set("X-GoNotify-App-Key", "gnk_api_old_token")
	oldRec := httptest.NewRecorder()
	router.ServeHTTP(oldRec, oldReq)
	if oldRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected old rotated key unauthorized, got %d body=%s", oldRec.Code, oldRec.Body.String())
	}
}

func TestOperatorCanQueryTasksDeliveriesAndDeadLettersByApp(t *testing.T) {
	repo := repository.NewMemoryTaskRepository()
	appService := service.NewAppService(repo)
	now := time.Date(2026, 5, 16, 9, 0, 0, 0, time.UTC)
	if err := repo.CreateApp(context.Background(), domain.App{ID: "app_query", Name: "Query App", Status: domain.AppStatusActive, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatalf("CreateApp app_query error = %v", err)
	}
	if err := repo.Create(context.Background(), domain.WebhookTask{ID: "task_query", AppID: "app_query", TargetURL: "https://example.com/query", Payload: map[string]any{"id": "query"}, Status: domain.StatusDeadLetter, MaxRetries: 1, CreatedAt: now, UpdatedAt: now}, domain.OutboxEvent{ID: "outbox_query", AppID: "app_query", TaskID: "task_query", Topic: domain.OutboxTopicWebhookDispatch, Status: domain.OutboxStatusFailed, CreatedAt: now, UpdatedAt: now}, domain.Delivery{ID: "delivery_query", AppID: "app_query", TaskID: "task_query", OutboxID: "outbox_query", ChannelType: domain.ChannelTypeWebhook, State: domain.DeliveryStateDeadLetter, IdempotencyKey: "task_query", MaxAttempts: 2, LastError: "terminal", LastFailureClass: domain.FailureClassTerminal, NextAttemptAt: now, DeadLetteredAt: &now, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatalf("Create app_query task error = %v", err)
	}
	if err := repo.Create(context.Background(), domain.WebhookTask{ID: "task_other", AppID: domain.DefaultAppID, TargetURL: "https://example.com/other", Payload: map[string]any{"id": "other"}, Status: domain.StatusPending, MaxRetries: 1, CreatedAt: now, UpdatedAt: now}, domain.OutboxEvent{ID: "outbox_other", AppID: domain.DefaultAppID, TaskID: "task_other", Topic: domain.OutboxTopicWebhookDispatch, Status: domain.OutboxStatusPending, CreatedAt: now, UpdatedAt: now}, domain.Delivery{ID: "delivery_other", AppID: domain.DefaultAppID, TaskID: "task_other", OutboxID: "outbox_other", ChannelType: domain.ChannelTypeWebhook, State: domain.DeliveryStatePending, IdempotencyKey: "task_other", MaxAttempts: 2, NextAttemptAt: now, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatalf("Create other task error = %v", err)
	}
	taskService := service.NewTaskServiceWithDefaultApp(repo, service.StaticIDGenerator("unused_task"), service.StaticIDGenerator("unused_outbox"), service.StaticIDGenerator("unused_delivery"), domain.DefaultAppID, service.NewTargetPolicy(service.TargetPolicyConfig{}))
	deliveryService := service.NewDeliveryService(repo)
	router := NewRouter(config.Config{ServiceName: "gonotify", Version: "dev", OperatorToken: "test-token", WebhookIngestToken: "ingest-token", DefaultAppID: domain.DefaultAppID, PublicRequestBodyLimitBytes: 1024}, taskService, deliveryService, fakeRuntimeStatus{ready: true, checks: map[string]string{"database": "ok"}}, appService)

	for _, tc := range []struct {
		path string
		want string
	}{
		{"/api/v1/apps/app_query/webhooks", "task_query"},
		{"/api/v1/deliveries?app_id=app_query", "delivery_query"},
		{"/api/v1/dead-letters?app_id=app_query", "delivery_query"},
	} {
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		withOperatorToken(req)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s expected 200, got %d body=%s", tc.path, rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), tc.want) || strings.Contains(rec.Body.String(), "task_other") || strings.Contains(rec.Body.String(), "delivery_other") {
			t.Fatalf("%s expected app-scoped result %q only, body=%s", tc.path, tc.want, rec.Body.String())
		}
	}
}

func TestOperatorDeliveryControlsCleanupAndAuditLog(t *testing.T) {
	repo := repository.NewMemoryTaskRepository()
	appService := service.NewAppService(repo)
	auditService := service.NewAuditService(repo).WithIDGenerator(service.SequenceIDGenerator("audit_cancel", "audit_pause", "audit_resume", "audit_batch", "audit_dry", "audit_execute"))
	operationsService := service.NewOperationsService(repo)
	now := time.Date(2026, 5, 16, 13, 0, 0, 0, time.UTC)
	_ = repo.CreateApp(context.Background(), domain.App{ID: "app_ops", Name: "Ops App", Status: domain.AppStatusActive, CreatedAt: now, UpdatedAt: now})
	pendingTask := domain.WebhookTask{ID: "task_ops_cancel", AppID: "app_ops", TargetURL: "https://example.com/cancel", Payload: map[string]any{"id": "cancel"}, Status: domain.StatusPending, MaxRetries: 3, CreatedAt: now, UpdatedAt: now}
	pendingOutbox := domain.OutboxEvent{ID: "outbox_ops_cancel", AppID: "app_ops", TaskID: pendingTask.ID, Topic: domain.OutboxTopicWebhookDispatch, Status: domain.OutboxStatusPending, CreatedAt: now, UpdatedAt: now}
	pendingDelivery := domain.Delivery{ID: "delivery_ops_cancel", AppID: "app_ops", TaskID: pendingTask.ID, OutboxID: pendingOutbox.ID, ChannelType: domain.ChannelTypeWebhook, State: domain.DeliveryStatePending, IdempotencyKey: pendingTask.ID, MaxAttempts: 4, NextAttemptAt: now, CreatedAt: now, UpdatedAt: now}
	if err := repo.Create(context.Background(), pendingTask, pendingOutbox, pendingDelivery); err != nil {
		t.Fatalf("Create pending delivery error = %v", err)
	}
	deadTask := domain.WebhookTask{ID: "task_ops_dead", AppID: "app_ops", TargetURL: "https://example.com/dead", Payload: map[string]any{"id": "dead"}, Status: domain.StatusDeadLetter, MaxRetries: 3, RetryCount: 3, CreatedAt: now, UpdatedAt: now}
	deadOutbox := domain.OutboxEvent{ID: "outbox_ops_dead", AppID: "app_ops", TaskID: deadTask.ID, Topic: domain.OutboxTopicWebhookDispatch, Status: domain.OutboxStatusFailed, CreatedAt: now, UpdatedAt: now}
	deadDelivery := domain.Delivery{ID: "delivery_ops_dead", AppID: "app_ops", TaskID: deadTask.ID, OutboxID: deadOutbox.ID, ChannelType: domain.ChannelTypeWebhook, State: domain.DeliveryStateDeadLetter, IdempotencyKey: deadTask.ID, AttemptCount: 3, MaxAttempts: 4, NextAttemptAt: now, CreatedAt: now, UpdatedAt: now}
	if err := repo.Create(context.Background(), deadTask, deadOutbox, deadDelivery); err != nil {
		t.Fatalf("Create dead-letter delivery error = %v", err)
	}
	old := time.Date(2026, 5, 1, 1, 0, 0, 0, time.UTC)
	oldTask := domain.WebhookTask{ID: "task_ops_cleanup", AppID: "app_ops", TargetURL: "https://example.com/cleanup", Payload: map[string]any{"id": "cleanup"}, Status: domain.StatusSucceeded, MaxRetries: 1, CreatedAt: old, UpdatedAt: old}
	oldOutbox := domain.OutboxEvent{ID: "outbox_ops_cleanup", AppID: "app_ops", TaskID: oldTask.ID, Topic: domain.OutboxTopicWebhookDispatch, Status: domain.OutboxStatusCompleted, CreatedAt: old, UpdatedAt: old, CompletedAt: &old}
	oldDelivery := domain.Delivery{ID: "delivery_ops_cleanup", AppID: "app_ops", TaskID: oldTask.ID, OutboxID: oldOutbox.ID, ChannelType: domain.ChannelTypeWebhook, State: domain.DeliveryStateSucceeded, IdempotencyKey: oldTask.ID, MaxAttempts: 2, NextAttemptAt: old, SucceededAt: &old, CreatedAt: old, UpdatedAt: old}
	if err := repo.Create(context.Background(), oldTask, oldOutbox, oldDelivery); err != nil {
		t.Fatalf("Create cleanup delivery error = %v", err)
	}
	taskService := service.NewTaskServiceWithDefaultApp(repo, service.StaticIDGenerator("unused_task_ops"), service.StaticIDGenerator("unused_outbox_ops"), service.StaticIDGenerator("unused_delivery_ops"), domain.DefaultAppID, service.NewTargetPolicy(service.TargetPolicyConfig{}))
	deliveryService := service.NewDeliveryService(repo)
	router := NewRouter(config.Config{ServiceName: "gonotify", Version: "dev", OperatorToken: "test-token", WebhookIngestToken: "ingest-token", DefaultAppID: domain.DefaultAppID, PublicRequestBodyLimitBytes: 1024}, taskService, deliveryService, fakeRuntimeStatus{ready: true, checks: map[string]string{"database": "ok"}}, appService, auditService, operationsService)

	cancelReq := httptest.NewRequest(http.MethodPost, "/api/v1/deliveries/delivery_ops_cancel/actions/cancel", nil)
	withOperatorToken(cancelReq)
	cancelRec := httptest.NewRecorder()
	router.ServeHTTP(cancelRec, cancelReq)
	if cancelRec.Code != http.StatusOK || !strings.Contains(cancelRec.Body.String(), domain.DeliveryStateCancelled) {
		t.Fatalf("expected cancel 200, got %d body=%s", cancelRec.Code, cancelRec.Body.String())
	}
	jobs, err := repo.ClaimDeliveries(context.Background(), "worker", 10, now.Add(time.Hour))
	if err != nil {
		t.Fatalf("ClaimDeliveries() error = %v", err)
	}
	for _, job := range jobs {
		if job.Delivery.ID == "delivery_ops_cancel" {
			t.Fatalf("cancelled delivery was claimed: %#v", jobs)
		}
	}

	pauseReq := httptest.NewRequest(http.MethodPost, "/api/v1/apps/app_ops/actions/pause-delivery", nil)
	withOperatorToken(pauseReq)
	pauseRec := httptest.NewRecorder()
	router.ServeHTTP(pauseRec, pauseReq)
	if pauseRec.Code != http.StatusOK || !strings.Contains(pauseRec.Body.String(), domain.AppStatusPaused) {
		t.Fatalf("expected pause 200, got %d body=%s", pauseRec.Code, pauseRec.Body.String())
	}
	jobs, err = repo.ClaimDeliveries(context.Background(), "worker", 10, now.Add(2*time.Hour))
	if err != nil || len(jobs) != 0 {
		t.Fatalf("expected paused app no claims, jobs=%#v err=%v", jobs, err)
	}
	resumeReq := httptest.NewRequest(http.MethodPost, "/api/v1/apps/app_ops/actions/resume-delivery", nil)
	withOperatorToken(resumeReq)
	resumeRec := httptest.NewRecorder()
	router.ServeHTTP(resumeRec, resumeReq)
	if resumeRec.Code != http.StatusOK || !strings.Contains(resumeRec.Body.String(), domain.AppStatusActive) {
		t.Fatalf("expected resume 200, got %d body=%s", resumeRec.Code, resumeRec.Body.String())
	}

	batchReq := httptest.NewRequest(http.MethodPost, "/api/v1/dead-letters/actions/replay", bytes.NewReader([]byte(`{"app_id":"app_ops","limit":10}`)))
	batchReq.Header.Set("Content-Type", "application/json")
	withOperatorToken(batchReq)
	batchRec := httptest.NewRecorder()
	router.ServeHTTP(batchRec, batchReq)
	if batchRec.Code != http.StatusOK || !strings.Contains(batchRec.Body.String(), "delivery_ops_dead") {
		t.Fatalf("expected batch replay 200, got %d body=%s", batchRec.Code, batchRec.Body.String())
	}

	cleanupBody := []byte(`{"before":"2026-05-02T00:00:00Z","limit":10}`)
	dryReq := httptest.NewRequest(http.MethodPost, "/api/v1/admin/cleanup/dry-run", bytes.NewReader(cleanupBody))
	dryReq.Header.Set("Content-Type", "application/json")
	withOperatorToken(dryReq)
	dryRec := httptest.NewRecorder()
	router.ServeHTTP(dryRec, dryReq)
	if dryRec.Code != http.StatusOK || !strings.Contains(dryRec.Body.String(), `"dry_run":true`) {
		t.Fatalf("expected cleanup dry-run 200, got %d body=%s", dryRec.Code, dryRec.Body.String())
	}
	if _, err := repo.GetByID(context.Background(), oldTask.ID); err != nil {
		t.Fatalf("dry-run should not delete old task: %v", err)
	}
	execReq := httptest.NewRequest(http.MethodPost, "/api/v1/admin/cleanup/execute", bytes.NewReader(cleanupBody))
	execReq.Header.Set("Content-Type", "application/json")
	withOperatorToken(execReq)
	execRec := httptest.NewRecorder()
	router.ServeHTTP(execRec, execReq)
	if execRec.Code != http.StatusOK || !strings.Contains(execRec.Body.String(), `"dry_run":false`) {
		t.Fatalf("expected cleanup execute 200, got %d body=%s", execRec.Code, execRec.Body.String())
	}
	if _, err := repo.GetByID(context.Background(), oldTask.ID); err != repository.ErrTaskNotFound {
		t.Fatalf("execute should delete old task, got %v", err)
	}

	auditReq := httptest.NewRequest(http.MethodGet, "/api/v1/audit-logs?app_id=app_ops", nil)
	withOperatorToken(auditReq)
	auditRec := httptest.NewRecorder()
	router.ServeHTTP(auditRec, auditReq)
	if auditRec.Code != http.StatusOK {
		t.Fatalf("expected audit log 200, got %d body=%s", auditRec.Code, auditRec.Body.String())
	}
	for _, want := range []string{"delivery.cancel", "app.pause_delivery", "app.resume_delivery", "dead_letters.batch_replay"} {
		if !strings.Contains(auditRec.Body.String(), want) {
			t.Fatalf("expected audit log to contain %s, body=%s", want, auditRec.Body.String())
		}
	}
}
