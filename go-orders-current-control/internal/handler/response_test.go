package handler

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDecodeJSON(t *testing.T) {
	cases := []struct {
		body   string
		status int
		code   string
	}{
		{`{"status":"processing"}`, 200, ""},
		{`null`, 400, "INVALID_JSON"},
		{`[]`, 400, "INVALID_JSON"},
		{``, 400, "INVALID_JSON"},
		{`{"status":`, 400, "INVALID_JSON"},
		{`{"status":3}`, 400, "INVALID_JSON"},
		{`{"other":1}`, 400, "INVALID_JSON"},
		{`{} {}`, 400, "INVALID_JSON"},
		{`{"status":"` + strings.Repeat("a", maxRequestBody) + `"}`, 413, "BODY_TOO_LARGE"},
	}
	for _, tc := range cases {
		t.Run(tc.code+"_"+tc.body[:min(len(tc.body), 20)], func(t *testing.T) {
			r := httptest.NewRequest("POST", "/", strings.NewReader(tc.body))
			w := httptest.NewRecorder()
			var value struct {
				Status string `json:"status"`
			}
			if ok := decodeJSON(w, r, &value); ok != (tc.status == 200) {
				t.Fatalf("decode result: %v", ok)
			}
			if w.Code != tc.status {
				t.Fatalf("status: %d, want %d", w.Code, tc.status)
			}
			if tc.status == 200 {
				if value.Status != "processing" {
					t.Fatalf("status value: %q", value.Status)
				}
			} else {
				var e errorResponse
				if err := json.Unmarshal(w.Body.Bytes(), &e); err != nil || e.Code != tc.code {
					t.Fatalf("error response: %s", w.Body.String())
				}
			}
		})
	}
}
