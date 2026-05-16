package app

import (
	"net/http"
	"time"

	"gonotify/internal/config"
)

func NewHTTPServer(cfg config.Config, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           handler,
		ReadTimeout:       defaultDuration(cfg.ReadTimeout, 10*time.Second),
		WriteTimeout:      defaultDuration(cfg.WriteTimeout, 10*time.Second),
		IdleTimeout:       defaultDuration(cfg.IdleTimeout, 60*time.Second),
		ReadHeaderTimeout: defaultDuration(cfg.ReadHeaderTimeout, 5*time.Second),
	}
}

func defaultDuration(value, fallback time.Duration) time.Duration {
	if value <= 0 {
		return fallback
	}

	return value
}
