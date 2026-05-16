package worker

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"gonotify/internal/domain"
)

type recordingTargetPolicy struct {
	mu    sync.Mutex
	calls []string
}

func (p *recordingTargetPolicy) ValidateDispatchTarget(_ context.Context, raw string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls = append(p.calls, raw)
	if len(p.calls) > 1 && (strings.Contains(raw, "127.0.0.1") || strings.Contains(raw, "localhost")) {
		return errors.New("unsafe target_url")
	}
	return nil
}

func (p *recordingTargetPolicy) callCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.calls)
}

func TestHTTPDispatcherRejectsUnsafeRedirectTarget(t *testing.T) {
	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://127.0.0.1:1/private", http.StatusFound)
	}))
	defer redirector.Close()

	policy := &recordingTargetPolicy{}
	dispatcher := NewHTTPDispatcher(time.Second, policy)
	_, err := dispatcher.Dispatch(context.Background(), domain.DeliveryJob{
		Task:     domain.WebhookTask{ID: "task_redirect", AppID: "app_redirect", TargetURL: redirector.URL, Payload: map[string]any{"ok": true}},
		Delivery: domain.Delivery{ID: "delivery_redirect", IdempotencyKey: "task_redirect"},
		Attempt:  domain.DeliveryAttempt{AttemptNumber: 1},
	})
	if err == nil || !strings.Contains(err.Error(), "unsafe target_url") {
		t.Fatalf("expected unsafe redirect rejection, got %v", err)
	}
	if policy.callCount() < 2 {
		t.Fatalf("expected original target and redirect target to be validated, calls=%d", policy.callCount())
	}
}

func TestHTTPDispatcherRedactsDownstreamErrorBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "secret_token=abc123", http.StatusInternalServerError)
	}))
	defer server.Close()

	dispatcher := NewHTTPDispatcher(time.Second, nil)
	_, err := dispatcher.Dispatch(context.Background(), domain.DeliveryJob{
		Task:     domain.WebhookTask{ID: "task_secret", AppID: "app_secret", TargetURL: server.URL, Payload: map[string]any{"ok": true}},
		Delivery: domain.Delivery{ID: "delivery_secret", IdempotencyKey: "task_secret"},
		Attempt:  domain.DeliveryAttempt{AttemptNumber: 1},
	})
	if err == nil {
		t.Fatal("expected non-2xx dispatch error")
	}
	if strings.Contains(err.Error(), "secret_token") || strings.Contains(err.Error(), "abc123") {
		t.Fatalf("expected downstream body to be redacted, got %q", err.Error())
	}
}
