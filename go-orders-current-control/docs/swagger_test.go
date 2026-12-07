package docs

import (
	"encoding/json"
	"testing"
)

func TestSwaggerContract(t *testing.T) {
	var spec struct {
		Paths map[string]map[string]struct {
			Responses map[string]json.RawMessage `json:"responses"`
		} `json:"paths"`
		Definitions map[string]struct {
			Properties map[string]json.RawMessage `json:"properties"`
		} `json:"definitions"`
	}
	if err := json.Unmarshal(specification, &spec); err != nil {
		t.Fatal(err)
	}
	routes := []struct {
		path, method string
		codes        []string
	}{
		{"/health", "get", []string{"200"}},
		{"/api/v1/orders", "get", []string{"200", "500"}},
		{"/api/v1/orders", "post", []string{"201", "400", "413", "500"}},
		{"/api/v1/orders/{id}", "get", []string{"200", "400", "404", "500"}},
		{"/api/v1/orders/{id}/status", "patch", []string{"200", "400", "404", "409", "413", "500"}},
		{"/api/v1/orders/{id}/history", "get", []string{"200", "400", "404", "500"}},
	}
	n := 0
	for _, methods := range spec.Paths {
		n += len(methods)
	}
	if n != len(routes) {
		t.Fatalf("documented routes=%d", n)
	}
	for _, r := range routes {
		for _, code := range r.codes {
			if _, ok := spec.Paths[r.path][r.method].Responses[code]; !ok {
				t.Errorf("missing %s %s %s", r.method, r.path, code)
			}
		}
	}
	for _, field := range []string{"id", "items", "total_price", "status", "created_at"} {
		if _, ok := spec.Definitions["order.Order"].Properties[field]; !ok {
			t.Errorf("missing order field %s", field)
		}
	}
	if _, ok := spec.Definitions["order.Order"].Properties["history"]; ok {
		t.Error("history is not part of order JSON")
	}
}
