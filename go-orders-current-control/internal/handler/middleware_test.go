package handler

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRecoveryAndLogging(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	handler := requestLoggingMiddleware(logger)(recoveryMiddleware(logger)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "10")
		panic("private information")
	})))
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest("GET", "/health", nil))
	if w.Code != 500 || w.Header().Get("Content-Length") != "" {
		t.Fatalf("response: %d %v", w.Code, w.Header())
	}
	var e errorResponse
	if err := json.Unmarshal(w.Body.Bytes(), &e); err != nil || e.Code != "INTERNAL_ERROR" || strings.Contains(w.Body.String(), "private information") {
		t.Fatalf("unsafe response: %s", w.Body.String())
	}
	id := w.Header().Get("X-Request-ID")
	if id == "" {
		t.Fatal("missing request ID")
	}
	lines := strings.Split(strings.TrimSpace(logs.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected two log entries, got %d", len(lines))
	}
	var entry map[string]any
	if err := json.Unmarshal([]byte(lines[1]), &entry); err != nil {
		t.Fatal(err)
	}
	if entry["status"] != float64(500) || entry["method"] != "GET" || entry["path"] != "/health" || entry["request_id"] != id || entry["duration"] == nil {
		t.Fatalf("request log: %v", entry)
	}
}

func TestRecoveryAfterResponseStarted(t *testing.T) {
	logger := slog.New(slog.NewJSONHandler(&bytes.Buffer{}, nil))
	handler := recoveryMiddleware(logger)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("partial"))
		panic("failure")
	}))
	w := httptest.NewRecorder()
	defer func() {
		if recovered := recover(); recovered != http.ErrAbortHandler {
			t.Fatalf("panic: %v", recovered)
		}
		if w.Body.String() != "partial" {
			t.Fatalf("body: %s", w.Body.String())
		}
	}()
	handler.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
}
