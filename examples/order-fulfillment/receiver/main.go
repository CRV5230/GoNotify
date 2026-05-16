package main

import (
	"encoding/json"
	"flag"
	"log"
	"net/http"
	"os"
	"sync"
	"time"
)

type eventRecord struct {
	ReceivedAt time.Time         `json:"received_at"`
	Path       string            `json:"path"`
	TaskID     string            `json:"task_id"`
	Attempt    int               `json:"attempt"`
	Headers    map[string]string `json:"headers"`
	Body       json.RawMessage   `json:"body"`
}

type receiver struct {
	mu       sync.Mutex
	attempts map[string]int
	events   []eventRecord
}

func main() {
	addr := flag.String("addr", "127.0.0.1:19080", "listen address")
	logPath := flag.String("log", "", "optional jsonl event log path")
	flag.Parse()

	r := &receiver{attempts: make(map[string]int)}
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	})
	mux.HandleFunc("/webhooks/success", r.handle(204, 0, *logPath))
	mux.HandleFunc("/webhooks/flaky", r.handle(204, 1, *logPath))
	mux.HandleFunc("/webhooks/dead-letter", r.handle(503, -1, *logPath))
	mux.HandleFunc("/events", r.eventsHandler)

	log.Printf("order fulfillment receiver listening on %s", *addr)
	if err := http.ListenAndServe(*addr, mux); err != nil {
		log.Fatal(err)
	}
}

func (r *receiver) handle(successStatus, failuresBeforeSuccess int, logPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		defer req.Body.Close()
		var body json.RawMessage
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			body = json.RawMessage(`{}`)
		}
		taskID := req.Header.Get("X-GoNotify-Task-Id")
		if taskID == "" {
			taskID = req.Header.Get("X-Gonotify-Task-Id")
		}
		if taskID == "" {
			taskID = "unknown"
		}

		r.mu.Lock()
		r.attempts[taskID]++
		attempt := r.attempts[taskID]
		record := eventRecord{
			ReceivedAt: time.Now().UTC(),
			Path:       req.URL.Path,
			TaskID:     taskID,
			Attempt:    attempt,
			Headers: map[string]string{
				"X-GoNotify-Task-Id": req.Header.Get("X-GoNotify-Task-Id"),
				"Content-Type":       req.Header.Get("Content-Type"),
			},
			Body: body,
		}
		r.events = append(r.events, record)
		r.mu.Unlock()

		if logPath != "" {
			appendJSONLine(logPath, record)
		}
		if failuresBeforeSuccess < 0 || attempt <= failuresBeforeSuccess {
			http.Error(w, "temporary downstream failure from example receiver", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(successStatus)
	}
}

func (r *receiver) eventsHandler(w http.ResponseWriter, _ *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"items": r.events, "count": len(r.events)})
}

func appendJSONLine(path string, record eventRecord) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		log.Printf("append event log: %v", err)
		return
	}
	defer f.Close()
	if err := json.NewEncoder(f).Encode(record); err != nil {
		log.Printf("encode event log: %v", err)
	}
}
