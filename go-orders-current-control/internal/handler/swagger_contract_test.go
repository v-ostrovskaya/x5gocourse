package handler_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"example.com/order-service/internal/handler"
	"example.com/order-service/internal/repository/memory"
	"example.com/order-service/internal/service"
	"github.com/go-chi/chi/v5"
)

type schema struct {
	Ref        string            `json:"$ref"`
	Type       string            `json:"type"`
	Items      *schema           `json:"items"`
	Properties map[string]schema `json:"properties"`
	Required   []string          `json:"required"`
}

func TestSwaggerMatchesActualRouterAndResponses(t *testing.T) {
	r := handler.NewRouter(service.NewOrderService(memory.NewOrderRepository()), slog.New(slog.NewJSONHandler(io.Discard, nil)), 10*time.Second)
	call := func(method, path, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)
		return w
	}
	var spec struct {
		Paths map[string]map[string]struct {
			Responses map[string]struct {
				Schema schema `json:"schema"`
			} `json:"responses"`
		} `json:"paths"`
		Definitions map[string]schema `json:"definitions"`
	}
	if err := json.Unmarshal(call("GET", "/swagger/doc.json", "").Body.Bytes(), &spec); err != nil {
		t.Fatal(err)
	}
	routes := map[string]bool{}
	if err := chi.Walk(r.(chi.Routes), func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if !strings.HasPrefix(route, "/swagger") {
			routes[strings.ToLower(method)+" "+route] = true
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for path, methods := range spec.Paths {
		for method := range methods {
			key := method + " " + path
			if !routes[key] {
				t.Errorf("documented route missing: %s", key)
			}
			delete(routes, key)
		}
	}
	if len(routes) != 0 {
		t.Errorf("undocumented routes: %v", routes)
	}
	var check func(schema, any)
	check = func(s schema, v any) {
		if s.Ref != "" {
			key := strings.TrimPrefix(s.Ref, "#/definitions/")
			def, ok := spec.Definitions[key]
			if !ok {
				t.Errorf("missing definition %s", key)
				return
			}
			check(def, v)
			return
		}
		switch s.Type {
		case "object":
			obj, ok := v.(map[string]any)
			if !ok {
				t.Errorf("expected object, got %T", v)
				return
			}
			for _, k := range s.Required {
				if _, ok := obj[k]; !ok {
					t.Errorf("required field missing: %s", k)
				}
			}
			for k, x := range obj {
				p, ok := s.Properties[k]
				if !ok {
					t.Errorf("undocumented response field: %s", k)
					continue
				}
				check(p, x)
			}
		case "array":
			a, ok := v.([]any)
			if !ok || s.Items == nil {
				t.Errorf("expected array, got %T", v)
				return
			}
			for _, x := range a {
				check(*s.Items, x)
			}
		case "integer":
			if _, ok := v.(json.Number); !ok {
				t.Errorf("expected integer, got %T", v)
			}
		case "string":
			if _, ok := v.(string); !ok {
				t.Errorf("expected string, got %T", v)
			}
		}
	}
	cases := []struct {
		method, path, template, body string
		code                         int
	}{
		{"GET", "/health", "/health", "", 200},
		{"POST", "/api/v1/orders", "/api/v1/orders", `{"items":[{"name":"Test","quantity":2,"price":50}]}`, 201},
		{"GET", "/api/v1/orders", "/api/v1/orders", "", 200},
		{"GET", "/api/v1/orders/1", "/api/v1/orders/{id}", "", 200},
		{"PATCH", "/api/v1/orders/1/status", "/api/v1/orders/{id}/status", `{"status":"completed"}`, 409},
		{"PATCH", "/api/v1/orders/1/status", "/api/v1/orders/{id}/status", `{"status":"processing"}`, 200},
		{"GET", "/api/v1/orders/1/history", "/api/v1/orders/{id}/history", "", 200},
		{"GET", "/api/v1/orders/999", "/api/v1/orders/{id}", "", 404},
		{"GET", "/api/v1/orders/abc", "/api/v1/orders/{id}", "", 400},
		{"POST", "/api/v1/orders", "/api/v1/orders", `{"items":[]}`, 400},
	}
	for _, c := range cases {
		w := call(c.method, c.path, c.body)
		if w.Code != c.code {
			t.Fatalf("%s %s: %d != %d", c.method, c.path, w.Code, c.code)
		}
		res, ok := spec.Paths[c.template][strings.ToLower(c.method)].Responses[httpCode(c.code)]
		if !ok {
			t.Errorf("response not documented: %s %d", c.template, c.code)
			continue
		}
		var value any
		dec := json.NewDecoder(w.Body)
		dec.UseNumber()
		if err := dec.Decode(&value); err != nil {
			t.Fatal(err)
		}
		check(res.Schema, value)
	}
	// All required schemas in the public contract have exact field sets.
	for name, want := range map[string][]string{"order.Order": {"id", "items", "total_price", "status", "created_at"}, "order.Item": {"name", "quantity", "price"}, "order.StatusChange": {"status", "changed_at"}, "order.CreateOrderInput": {"items"}, "order.UpdateStatusInput": {"status"}, "handler.errorResponse": {"error", "code"}, "handler.healthResponse": {"status"}} {
		got := []string{}
		for k := range spec.Definitions[name].Properties {
			got = append(got, k)
		}
		sort.Strings(got)
		sort.Strings(want)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s fields %v != %v", name, got, want)
		}
	}
}
func httpCode(n int) string { return strconv.Itoa(n) }
