package handler_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"example.com/order-service/internal/handler"
	"example.com/order-service/internal/order"
	"example.com/order-service/internal/repository/memory"
	"example.com/order-service/internal/service"
)

func TestRouter(t *testing.T) {
	router := handler.NewRouter(service.NewOrderService(memory.NewOrderRepository()), slog.New(slog.NewJSONHandler(io.Discard, nil)), 10*time.Second)
	cases := []struct {
		method, path, body string
		status             int
		code               string
	}{
		{"GET", "/health", "", 200, ""},
		{"GET", "/api/v1/orders", "", 200, ""},
		{"POST", "/api/v1/orders", `{"items":[]}`, 400, "INVALID_ORDER"},
		{"POST", "/api/v1/orders", `{"items":[{"name":"bad\u0000name","quantity":1,"price":1}]}`, 400, "INVALID_ORDER"},
		{"GET", "/unknown", "", 404, "NOT_FOUND"},
		{"POST", "/api/v1/orders", `{"items":[{"name":"Keyboard","quantity":2,"price":500000}]}`, 201, ""},
		{"GET", "/api/v1/orders/1", "", 200, ""},
		{"GET", "/api/v1/orders/999", "", 404, "ORDER_NOT_FOUND"},
		{"GET", "/api/v1/orders/abc", "", 400, "INVALID_ID"},
		{"PATCH", "/api/v1/orders/1/status", `{"status":"completed"}`, 409, "INVALID_STATUS_TRANSITION"},
		{"PATCH", "/api/v1/orders/1/status", `{"status":"processing"}`, 200, ""},
		{"GET", "/api/v1/orders/1/history", "", 200, ""},
		{"DELETE", "/api/v1/orders/1", "", 405, "METHOD_NOT_ALLOWED"},
		{"GET", "/swagger/doc.json", "", 200, ""},
		{"GET", "/swagger/index.html", "", 200, ""},
		{"GET", "/swagger/swagger-ui.css", "", 200, ""},
		{"GET", "/swagger/swagger-ui-bundle.js", "", 200, ""},
	}
	for _, tc := range cases {
		t.Run(tc.method+" "+tc.path+" "+tc.code, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			if w.Code != tc.status {
				t.Fatalf("status=%d, want %d", w.Code, tc.status)
			}
			if w.Header().Get("X-Request-ID") == "" {
				t.Fatal("missing request ID")
			}
			if tc.status == 405 && w.Header().Get("Allow") != "GET" {
				t.Fatalf("Allow: %v", w.Header().Values("Allow"))
			}
			if tc.code != "" {
				var result struct {
					Error string `json:"error"`
					Code  string `json:"code"`
				}
				if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || result.Code != tc.code || result.Error == "" {
					t.Fatalf("response: %s", w.Body.String())
				}
			}
		})
	}
}

// Only List is used by this test; the embedded interface makes unintended calls fail.
type deadlineService struct {
	handler.OrderService
	observed chan error
}

func (s deadlineService) List(ctx context.Context) ([]order.Order, error) {
	select {
	case <-ctx.Done():
		s.observed <- ctx.Err()
		return nil, ctx.Err()
	case <-time.After(2 * time.Second):
		s.observed <- nil
		return nil, nil
	}
}

func TestRouterPropagatesConfiguredDeadline(t *testing.T) {
	svc := deadlineService{observed: make(chan error, 1)}
	router := handler.NewRouter(svc, slog.New(slog.NewJSONHandler(io.Discard, nil)), 25*time.Millisecond)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/orders", nil))
	select {
	case err := <-svc.observed:
		if err != context.DeadlineExceeded {
			t.Fatalf("request context: %v", err)
		}
	default:
		t.Fatal("service was not called")
	}
	if w.Code != 500 {
		t.Fatalf("unexpected response: %d %s", w.Code, w.Body.String())
	}
}
