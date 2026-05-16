package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type client struct {
	baseURL       string
	operatorToken string
	http          *http.Client
}

type app struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`
}

type appKey struct {
	ID          string `json:"id"`
	AppID       string `json:"app_id"`
	Name        string `json:"name"`
	TokenPrefix string `json:"token_prefix"`
	Status      string `json:"status"`
}

type appKeyWithToken struct {
	Key   appKey `json:"key"`
	Token string `json:"token"`
}

type taskCreateResponse struct {
	TaskID    string `json:"task_id"`
	AppID     string `json:"app_id"`
	Status    string `json:"status"`
	DedupeKey string `json:"dedupe_key"`
}

type batchResult struct {
	BatchID string            `json:"batch_id"`
	Items   []batchItemResult `json:"items"`
}

type batchItemResult struct {
	Index     int    `json:"index"`
	ClientID  string `json:"client_id"`
	Status    string `json:"status"`
	TaskID    string `json:"task_id"`
	DedupeKey string `json:"dedupe_key"`
	Error     string `json:"error"`
}

type task struct {
	ID         string         `json:"id"`
	AppID      string         `json:"app_id"`
	TargetURL  string         `json:"target_url"`
	DedupeKey  string         `json:"dedupe_key"`
	Payload    map[string]any `json:"payload"`
	Status     string         `json:"status"`
	MaxRetries int            `json:"max_retries"`
	RetryCount int            `json:"retry_count"`
}

type deliverySummary struct {
	ID             string `json:"id"`
	AppID          string `json:"app_id"`
	TaskID         string `json:"task_id"`
	State          string `json:"state"`
	AttemptCount   int    `json:"attempt_count"`
	MaxAttempts    int    `json:"max_attempts"`
	LastHTTPStatus int    `json:"last_http_status"`
	LastError      string `json:"last_error"`
}

type listDeliveriesResponse struct {
	Items []deliverySummary `json:"items"`
}

type listTasksResponse struct {
	Items []task `json:"items"`
}

type listAuditResponse struct {
	Items []map[string]any `json:"items"`
}

type cleanupResult struct {
	DryRun             bool `json:"dry_run"`
	TerminalCandidates int  `json:"terminal_candidates"`
	Attempts           int  `json:"attempts"`
	Deliveries         int  `json:"deliveries"`
	OutboxEvents       int  `json:"outbox_events"`
	Tasks              int  `json:"tasks"`
}

type smokeSummary struct {
	AppID                    string            `json:"app_id"`
	InitialKeyPrefix         string            `json:"initial_key_prefix"`
	RotatedKeyPrefix         string            `json:"rotated_key_prefix"`
	PressureGuardKind        string            `json:"pressure_guard_kind"`
	BatchStatusCounts        map[string]int    `json:"batch_status_counts"`
	AppScopedReadTaskID      string            `json:"app_scoped_read_task_id"`
	FlakyTaskID              string            `json:"flaky_task_id"`
	FlakyAttempts            int               `json:"flaky_attempts"`
	PauseResumeTaskID        string            `json:"pause_resume_task_id"`
	PauseObservedState       string            `json:"pause_observed_state"`
	OldKeyRejected           bool              `json:"old_key_rejected"`
	NewKeyTaskID             string            `json:"new_key_task_id"`
	ListedAppTasks           int               `json:"listed_app_tasks"`
	AuditLogCount            int               `json:"audit_log_count"`
	CleanupDryRunCandidates  int               `json:"cleanup_dry_run_candidates"`
	DeliveryTerminalStatuses map[string]string `json:"delivery_terminal_statuses"`
}

type pressureSummary struct {
	Requests       int            `json:"requests"`
	Concurrency    int            `json:"concurrency"`
	Duration       string         `json:"duration"`
	HTTPStatus     map[int]int    `json:"http_status"`
	TaskStatuses   map[string]int `json:"task_statuses"`
	ErrorCount     int64          `json:"error_count"`
	CreatedSamples []string       `json:"created_samples"`
}

func main() {
	var (
		baseURL       = flag.String("base-url", envOr("GONOTIFY_EXAMPLE_BASE_URL", "http://127.0.0.1:8080"), "GoNotify base URL")
		operatorToken = flag.String("operator-token", os.Getenv("GONOTIFY_OPERATOR_TOKEN"), "operator token")
		callbackURL   = flag.String("callback-url", "http://127.0.0.1:19080", "example receiver base URL")
		mode          = flag.String("mode", "smoke", "smoke, pressure, or all")
		requests      = flag.Int("requests", 50, "pressure requests")
		concurrency   = flag.Int("concurrency", 8, "pressure concurrency")
		timeout       = flag.Duration("timeout", 30*time.Second, "HTTP timeout")
	)
	flag.Parse()
	if strings.TrimSpace(*operatorToken) == "" {
		log.Fatal("operator-token is required")
	}
	c := &client{baseURL: strings.TrimRight(*baseURL, "/"), operatorToken: *operatorToken, http: &http.Client{Timeout: *timeout}}
	ctx := context.Background()

	switch *mode {
	case "smoke":
		summary, err := runSmoke(ctx, c, strings.TrimRight(*callbackURL, "/"))
		exitWithJSON(summary, err)
	case "pressure":
		summary, err := runPressure(ctx, c, strings.TrimRight(*callbackURL, "/"), *requests, *concurrency)
		exitWithJSON(summary, err)
	case "all":
		smoke, err := runSmoke(ctx, c, strings.TrimRight(*callbackURL, "/"))
		if err != nil {
			exitWithJSON(map[string]any{"smoke": smoke}, err)
		}
		pressure, err := runPressure(ctx, c, strings.TrimRight(*callbackURL, "/"), *requests, *concurrency)
		exitWithJSON(map[string]any{"smoke": smoke, "pressure": pressure}, err)
	default:
		log.Fatalf("unknown mode %q", *mode)
	}
}

func runSmoke(ctx context.Context, c *client, callbackURL string) (smokeSummary, error) {
	stamp := time.Now().UTC().Format("20060102T150405")
	summary := smokeSummary{BatchStatusCounts: map[string]int{}, DeliveryTerminalStatuses: map[string]string{}}
	if err := c.get(ctx, "/health", "", nil, http.StatusOK); err != nil {
		return summary, err
	}
	if err := c.get(ctx, "/ready", "", nil, http.StatusOK); err != nil {
		return summary, err
	}
	var diagnostics map[string]any
	if err := c.get(ctx, "/admin/v1/diagnostics/runtime", "operator", &diagnostics, http.StatusOK); err != nil {
		return summary, err
	}
	if guard, ok := diagnostics["pressure_guard"].(map[string]any); ok {
		summary.PressureGuardKind, _ = guard["kind"].(string)
	}

	var createdApp app
	if err := c.post(ctx, "/api/v1/apps", "operator", map[string]any{"name": "example order fulfillment " + stamp}, &createdApp, http.StatusCreated); err != nil {
		return summary, err
	}
	summary.AppID = createdApp.ID
	var initialKey appKeyWithToken
	if err := c.post(ctx, "/api/v1/apps/"+url.PathEscape(createdApp.ID)+"/keys", "operator", map[string]any{"name": "orders-primary"}, &initialKey, http.StatusCreated); err != nil {
		return summary, err
	}
	summary.InitialKeyPrefix = initialKey.Key.TokenPrefix

	batchBody := map[string]any{"items": []map[string]any{
		{"client_id": "order-paid-1001", "target_url": callbackURL + "/webhooks/success", "payload": map[string]any{"event": "order.paid", "order_id": "1001"}, "max_retries": 2, "dedupe_key": "order-1001-paid-" + stamp},
		{"client_id": "order-paid-1001-duplicate", "target_url": callbackURL + "/webhooks/success", "payload": map[string]any{"event": "order.paid", "order_id": "1001"}, "max_retries": 2, "dedupe_key": "order-1001-paid-" + stamp},
		{"client_id": "order-missing-payload", "target_url": callbackURL + "/webhooks/success", "dedupe_key": "missing-payload-" + stamp},
		{"client_id": "order-packed-1002", "target_url": callbackURL + "/webhooks/success", "payload": map[string]any{"event": "order.packed", "order_id": "1002"}, "max_retries": 2, "dedupe_key": "order-1002-packed-" + stamp},
	}}
	var batch batchResult
	if err := c.postWithToken(ctx, "/api/v1/webhooks/batch", initialKey.Token, batchBody, &batch, http.StatusMultiStatus); err != nil {
		return summary, err
	}
	var firstCreated string
	for _, item := range batch.Items {
		summary.BatchStatusCounts[item.Status]++
		if item.Status == "created" && firstCreated == "" {
			firstCreated = item.TaskID
		}
	}
	if firstCreated == "" {
		return summary, errors.New("batch did not create any task")
	}
	summary.AppScopedReadTaskID = firstCreated
	var firstTask task
	if err := c.getWithToken(ctx, "/api/v1/webhooks/"+url.PathEscape(firstCreated), initialKey.Token, &firstTask, http.StatusOK); err != nil {
		return summary, err
	}
	if firstTask.AppID != createdApp.ID {
		return summary, fmt.Errorf("app-scoped read returned app %s, want %s", firstTask.AppID, createdApp.ID)
	}

	flakyTask, err := createWebhook(ctx, c, initialKey.Token, callbackURL+"/webhooks/flaky", "order-flaky-"+stamp, map[string]any{"event": "order.payment_retry", "order_id": "1003"}, 2)
	if err != nil {
		return summary, err
	}
	summary.FlakyTaskID = flakyTask.TaskID
	flakyDelivery, err := waitDelivery(ctx, c, flakyTask.TaskID, func(d deliverySummary) bool {
		return d.State == "succeeded" && d.AttemptCount >= 2
	}, 12*time.Second)
	if err != nil {
		return summary, err
	}
	summary.FlakyAttempts = flakyDelivery.AttemptCount
	summary.DeliveryTerminalStatuses[flakyTask.TaskID] = flakyDelivery.State

	if err := c.post(ctx, "/api/v1/apps/"+url.PathEscape(createdApp.ID)+"/actions/pause-delivery", "operator", nil, nil, http.StatusOK); err != nil {
		return summary, err
	}
	pausedTask, err := createWebhook(ctx, c, initialKey.Token, callbackURL+"/webhooks/success", "order-paused-"+stamp, map[string]any{"event": "order.shipment_requested", "order_id": "1004"}, 2)
	if err != nil {
		return summary, err
	}
	summary.PauseResumeTaskID = pausedTask.TaskID
	time.Sleep(500 * time.Millisecond)
	pausedDelivery, err := firstDelivery(ctx, c, pausedTask.TaskID)
	if err != nil {
		return summary, err
	}
	summary.PauseObservedState = pausedDelivery.State
	if pausedDelivery.State != "pending" {
		return summary, fmt.Errorf("expected paused app delivery to stay pending briefly, got %s", pausedDelivery.State)
	}
	if err := c.post(ctx, "/api/v1/apps/"+url.PathEscape(createdApp.ID)+"/actions/resume-delivery", "operator", nil, nil, http.StatusOK); err != nil {
		return summary, err
	}
	resumedDelivery, err := waitDelivery(ctx, c, pausedTask.TaskID, func(d deliverySummary) bool { return d.State == "succeeded" }, 12*time.Second)
	if err != nil {
		return summary, err
	}
	summary.DeliveryTerminalStatuses[pausedTask.TaskID] = resumedDelivery.State

	var rotated appKeyWithToken
	if err := c.post(ctx, "/api/v1/apps/"+url.PathEscape(createdApp.ID)+"/keys/actions/rotate", "operator", map[string]any{"name": "orders-rotated"}, &rotated, http.StatusCreated); err != nil {
		return summary, err
	}
	summary.RotatedKeyPrefix = rotated.Key.TokenPrefix
	oldKeyResp, err := c.rawPostWithToken(ctx, "/api/v1/webhooks", initialKey.Token, map[string]any{"target_url": callbackURL + "/webhooks/success", "payload": map[string]any{"event": "old_key_should_fail"}})
	if err != nil {
		return summary, err
	}
	_ = oldKeyResp.Body.Close()
	summary.OldKeyRejected = oldKeyResp.StatusCode == http.StatusUnauthorized
	if !summary.OldKeyRejected {
		return summary, fmt.Errorf("expected old app key to be rejected, got HTTP %d", oldKeyResp.StatusCode)
	}
	newKeyTask, err := createWebhook(ctx, c, rotated.Token, callbackURL+"/webhooks/success", "order-new-key-"+stamp, map[string]any{"event": "order.completed", "order_id": "1005"}, 2)
	if err != nil {
		return summary, err
	}
	summary.NewKeyTaskID = newKeyTask.TaskID
	newKeyDelivery, err := waitDelivery(ctx, c, newKeyTask.TaskID, func(d deliverySummary) bool { return d.State == "succeeded" }, 12*time.Second)
	if err != nil {
		return summary, err
	}
	summary.DeliveryTerminalStatuses[newKeyTask.TaskID] = newKeyDelivery.State

	var tasks listTasksResponse
	if err := c.get(ctx, "/api/v1/apps/"+url.PathEscape(createdApp.ID)+"/webhooks?limit=20", "operator", &tasks, http.StatusOK); err != nil {
		return summary, err
	}
	summary.ListedAppTasks = len(tasks.Items)
	var audits listAuditResponse
	if err := c.get(ctx, "/api/v1/audit-logs?app_id="+url.QueryEscape(createdApp.ID)+"&limit=20", "operator", &audits, http.StatusOK); err != nil {
		return summary, err
	}
	summary.AuditLogCount = len(audits.Items)
	var cleanup cleanupResult
	cutoff := time.Now().UTC().Add(time.Hour).Format(time.RFC3339)
	if err := c.post(ctx, "/api/v1/admin/cleanup/dry-run", "operator", map[string]any{"before": cutoff, "limit": 20}, &cleanup, http.StatusOK); err != nil {
		return summary, err
	}
	summary.CleanupDryRunCandidates = cleanup.TerminalCandidates
	return summary, nil
}

func runPressure(ctx context.Context, c *client, callbackURL string, requests, concurrency int) (pressureSummary, error) {
	if requests <= 0 {
		requests = 1
	}
	if concurrency <= 0 {
		concurrency = 1
	}
	stamp := time.Now().UTC().Format("20060102T150405")
	var createdApp app
	if err := c.post(ctx, "/api/v1/apps", "operator", map[string]any{"name": "example pressure " + stamp}, &createdApp, http.StatusCreated); err != nil {
		return pressureSummary{}, err
	}
	var key appKeyWithToken
	if err := c.post(ctx, "/api/v1/apps/"+url.PathEscape(createdApp.ID)+"/keys", "operator", map[string]any{"name": "pressure-key"}, &key, http.StatusCreated); err != nil {
		return pressureSummary{}, err
	}
	started := time.Now()
	summary := pressureSummary{Requests: requests, Concurrency: concurrency, HTTPStatus: map[int]int{}, TaskStatuses: map[string]int{}}
	var mu sync.Mutex
	var seq atomic.Int64
	var errorCount atomic.Int64
	jobs := make(chan int)
	var wg sync.WaitGroup
	for i := 0; i < concurrency; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range jobs {
				id := seq.Add(1)
				resp, err := c.rawPostWithToken(ctx, "/api/v1/webhooks", key.Token, map[string]any{
					"target_url":  callbackURL + "/webhooks/success",
					"payload":     map[string]any{"event": "pressure.order.created", "sequence": id},
					"max_retries": 1,
					"dedupe_key":  fmt.Sprintf("pressure-%s-%04d", stamp, id),
				})
				if err != nil {
					errorCount.Add(1)
					continue
				}
				var parsed taskCreateResponse
				_ = json.NewDecoder(resp.Body).Decode(&parsed)
				_ = resp.Body.Close()
				mu.Lock()
				summary.HTTPStatus[resp.StatusCode]++
				if parsed.Status != "" {
					summary.TaskStatuses[parsed.Status]++
				}
				if parsed.TaskID != "" && len(summary.CreatedSamples) < 5 {
					summary.CreatedSamples = append(summary.CreatedSamples, parsed.TaskID)
				}
				mu.Unlock()
			}
		}()
	}
	for i := 0; i < requests; i++ {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	summary.ErrorCount = errorCount.Load()
	summary.Duration = time.Since(started).String()
	sort.Strings(summary.CreatedSamples)
	return summary, nil
}

func createWebhook(ctx context.Context, c *client, appKey, targetURL, dedupeKey string, payload map[string]any, maxRetries int) (taskCreateResponse, error) {
	var out taskCreateResponse
	err := c.postWithToken(ctx, "/api/v1/webhooks", appKey, map[string]any{
		"target_url":  targetURL,
		"payload":     payload,
		"max_retries": maxRetries,
		"dedupe_key":  dedupeKey,
	}, &out, http.StatusCreated)
	return out, err
}

func waitDelivery(ctx context.Context, c *client, taskID string, done func(deliverySummary) bool, timeout time.Duration) (deliverySummary, error) {
	deadline := time.Now().Add(timeout)
	var last deliverySummary
	for time.Now().Before(deadline) {
		d, err := firstDelivery(ctx, c, taskID)
		if err != nil {
			return last, err
		}
		last = d
		if done(d) {
			return d, nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	return last, fmt.Errorf("delivery %s did not reach expected state before timeout; last=%+v", taskID, last)
}

func firstDelivery(ctx context.Context, c *client, taskID string) (deliverySummary, error) {
	var out listDeliveriesResponse
	if err := c.get(ctx, "/api/v1/deliveries?task_id="+url.QueryEscape(taskID)+"&limit=1", "operator", &out, http.StatusOK); err != nil {
		return deliverySummary{}, err
	}
	if len(out.Items) == 0 {
		return deliverySummary{}, fmt.Errorf("no delivery found for task %s", taskID)
	}
	return out.Items[0], nil
}

func (c *client) get(ctx context.Context, path, auth string, out any, want ...int) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return err
	}
	c.applyAuth(req, auth)
	return c.do(req, out, want...)
}

func (c *client) getWithToken(ctx context.Context, path, token string, out any, want ...int) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("X-GoNotify-App-Key", token)
	return c.do(req, out, want...)
}

func (c *client) post(ctx context.Context, path, auth string, body, out any, want ...int) error {
	req, err := c.newJSONRequest(ctx, path, body)
	if err != nil {
		return err
	}
	c.applyAuth(req, auth)
	return c.do(req, out, want...)
}

func (c *client) postWithToken(ctx context.Context, path, token string, body, out any, want ...int) error {
	resp, err := c.rawPostWithToken(ctx, path, token, body)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return decodeExpected(resp, out, want...)
}

func (c *client) rawPostWithToken(ctx context.Context, path, token string, body any) (*http.Response, error) {
	req, err := c.newJSONRequest(ctx, path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-GoNotify-App-Key", token)
	return c.http.Do(req)
}

func (c *client) newJSONRequest(ctx context.Context, path string, body any) (*http.Request, error) {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, reader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	return req, nil
}

func (c *client) do(req *http.Request, out any, want ...int) error {
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return decodeExpected(resp, out, want...)
}

func (c *client) applyAuth(req *http.Request, auth string) {
	if auth == "operator" {
		req.Header.Set("X-GoNotify-Operator-Token", c.operatorToken)
	}
}

func decodeExpected(resp *http.Response, out any, want ...int) error {
	raw, _ := io.ReadAll(resp.Body)
	if !statusAllowed(resp.StatusCode, want) {
		return fmt.Errorf("%s %s returned HTTP %d: %s", resp.Request.Method, resp.Request.URL.Path, resp.StatusCode, string(raw))
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return fmt.Errorf("decode response from %s: %w; body=%s", resp.Request.URL.Path, err, string(raw))
		}
	}
	return nil
}

func statusAllowed(got int, want []int) bool {
	for _, item := range want {
		if got == item {
			return true
		}
	}
	return false
}

func exitWithJSON(value any, err error) {
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	if encodeErr := encoder.Encode(value); encodeErr != nil {
		log.Printf("encode summary: %v", encodeErr)
	}
	if err != nil {
		log.Fatal(err)
	}
}

func envOr(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}
