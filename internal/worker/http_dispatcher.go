package worker

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"gonotify/internal/domain"
)

type DispatchError struct {
	StatusCode int
	Message    string
	Retryable  bool
}

func (e *DispatchError) Error() string {
	if e.StatusCode > 0 {
		return fmt.Sprintf("unexpected status code: %d: %s", e.StatusCode, e.Message)
	}
	return e.Message
}

type HTTPDispatcher struct {
	client       *http.Client
	targetPolicy serviceTargetPolicy
}

type serviceTargetPolicy interface {
	ValidateDispatchTarget(ctx context.Context, raw string) error
}

type dialTargetPolicy interface {
	DialContext(ctx context.Context, network, address string) (net.Conn, error)
}

func NewHTTPDispatcher(timeout time.Duration, targetPolicy serviceTargetPolicy) *HTTPDispatcher {
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if dialPolicy, ok := targetPolicy.(dialTargetPolicy); ok {
		transport.DialContext = dialPolicy.DialContext
	}
	client := &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if targetPolicy == nil {
				return nil
			}
			return targetPolicy.ValidateDispatchTarget(req.Context(), req.URL.String())
		},
	}
	return &HTTPDispatcher{client: client, targetPolicy: targetPolicy}
}

func (d *HTTPDispatcher) Dispatch(ctx context.Context, job domain.DeliveryJob) (int, error) {
	body, err := json.Marshal(job.Task.Payload)
	if err != nil {
		return 0, &DispatchError{Message: fmt.Sprintf("marshal payload: %v", err), Retryable: false}
	}
	if d.targetPolicy != nil {
		if err := d.targetPolicy.ValidateDispatchTarget(ctx, job.Task.TargetURL); err != nil {
			return 0, &DispatchError{Message: err.Error(), Retryable: false}
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, job.Task.TargetURL, bytes.NewReader(body))
	if err != nil {
		return 0, &DispatchError{Message: err.Error(), Retryable: false}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-GoNotify-Task-ID", job.Task.ID)
	req.Header.Set("X-GoNotify-App-ID", job.Task.AppID)
	req.Header.Set("X-GoNotify-Delivery-ID", job.Delivery.ID)
	req.Header.Set("X-GoNotify-Delivery-Attempt", fmt.Sprintf("%d", job.Attempt.AttemptNumber))
	req.Header.Set("X-GoNotify-Idempotency-Key", job.Delivery.IdempotencyKey)

	resp, err := d.client.Do(req)
	if err != nil {
		return 0, &DispatchError{Message: err.Error(), Retryable: true}
	}
	defer resp.Body.Close()

	if resp.StatusCode >= http.StatusOK && resp.StatusCode < http.StatusMultipleChoices {
		return resp.StatusCode, nil
	}
	message := redactDownstreamError(resp.Body)
	return 0, &DispatchError{StatusCode: resp.StatusCode, Message: message, Retryable: isRetryableStatus(resp.StatusCode)}
}

func redactDownstreamError(body io.Reader) string {
	data, err := io.ReadAll(io.LimitReader(body, 512))
	if err != nil {
		return "downstream returned non-success status"
	}
	if strings.TrimSpace(string(data)) == "" {
		return "downstream returned non-success status"
	}
	return "downstream response body redacted"
}

func isRetryableStatus(code int) bool {
	if code == http.StatusRequestTimeout || code == http.StatusTooManyRequests || code == http.StatusTooEarly {
		return true
	}
	return code >= http.StatusInternalServerError
}
