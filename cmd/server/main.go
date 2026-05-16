package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os/signal"
	"syscall"

	"gonotify/internal/app"
	"gonotify/internal/config"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("load config: %v", err)
	}
	rootCtx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	runtime, err := app.BuildRuntime(rootCtx, cfg)
	if err != nil {
		log.Fatalf("bootstrap runtime: %v", err)
	}
	defer runtime.DB.Close()
	serverErrCh := make(chan error, 1)
	pollerErrCh := make(chan error, 1)
	if runtime.Poller != nil {
		go func() {
			if err := runtime.Poller.Run(rootCtx); err != nil && !errors.Is(err, context.Canceled) {
				if runtime.Worker != nil {
					runtime.Worker.MarkError(err)
				}
				log.Printf("delivery poller stopped with error: %v", err)
				pollerErrCh <- err
				return
			}
			pollerErrCh <- nil
		}()
	}
	if runtime.Server != nil {
		go func() {
			log.Printf("GoNotify listening on %s", cfg.HTTPAddr)
			if err := runtime.Server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				serverErrCh <- err
				return
			}
			serverErrCh <- nil
		}()
	}
	select {
	case <-rootCtx.Done():
		if runtime.Server != nil {
			shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
			defer cancel()
			if err := runtime.Server.Shutdown(shutdownCtx); err != nil {
				log.Fatalf("graceful shutdown failed: %v", err)
			}
		}
		log.Printf("GoNotify shutdown complete")
	case err := <-serverErrCh:
		if err != nil {
			log.Fatalf("server exited with error: %v", err)
		}
	case err := <-pollerErrCh:
		if err != nil {
			log.Fatalf("delivery poller exited with error: %v", err)
		}
	}
}
