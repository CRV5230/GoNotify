package app

import (
	"net/http"
	"testing"
	"time"

	"gonotify/internal/config"
)

func TestNewHTTPServerUsesConfig(t *testing.T) {
	handler := http.NewServeMux()

	srv := NewHTTPServer(config.Config{
		HTTPAddr:        ":8088",
		ShutdownTimeout: 12 * time.Second,
	}, handler)

	if srv.Addr != ":8088" {
		t.Fatalf("expected addr :8088, got %q", srv.Addr)
	}

	if srv.Handler == nil {
		t.Fatal("expected non-nil handler")
	}

	if srv.ReadHeaderTimeout <= 0 {
		t.Fatalf("expected positive read header timeout, got %v", srv.ReadHeaderTimeout)
	}

	if srv.IdleTimeout <= 0 {
		t.Fatalf("expected positive idle timeout, got %v", srv.IdleTimeout)
	}
}
