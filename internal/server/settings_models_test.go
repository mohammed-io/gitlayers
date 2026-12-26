package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestModelSettingsRoundTripOverHTTP(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	s := &Server{}

	body := `{"defaultProvider":"codex","defaultModel":"gpt-a","defaultEffort":"high",
		"steps":{"review":{"provider":"claude","model":"","effort":""}},
		"providers":{"claude":{"model":"claude-b","effort":"low","steps":{"describe":{"model":"c-d","effort":""}}}}}`
	put := httptest.NewRecorder()
	s.putModelSettings(put, httptest.NewRequest(http.MethodPut, "/api/settings/models", strings.NewReader(body)))
	if put.Code != http.StatusOK {
		t.Fatalf("PUT status = %d body %s", put.Code, put.Body.String())
	}

	get := httptest.NewRecorder()
	s.getModelSettings(get, httptest.NewRequest(http.MethodGet, "/api/settings/models", nil))
	var got struct {
		DefaultProvider string `json:"defaultProvider"`
		DefaultModel    string `json:"defaultModel"`
		DefaultEffort   string `json:"defaultEffort"`
		Steps           map[string]struct {
			Provider string `json:"provider"`
		} `json:"steps"`
		Providers map[string]struct {
			Model  string `json:"model"`
			Effort string `json:"effort"`
		} `json:"providers"`
	}
	if err := json.Unmarshal(get.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode GET: %v body %s", err, get.Body.String())
	}
	if got.DefaultProvider != "codex" || got.DefaultModel != "gpt-a" || got.DefaultEffort != "high" {
		t.Errorf("defaults = %+v", got)
	}
	if got.Steps["review"].Provider != "claude" {
		t.Errorf("review provider = %q", got.Steps["review"].Provider)
	}
	if got.Providers["claude"].Model != "claude-b" || got.Providers["claude"].Effort != "low" {
		t.Errorf("claude = %+v", got.Providers["claude"])
	}
}

func TestPutModelSettingsRejectsBadInput(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	s := &Server{}
	cases := map[string]struct {
		body string
		code int
	}{
		"unknown provider": {`{"defaultProvider":"gemini"}`, http.StatusBadRequest},
		"unknown field":    {`{"defaultProvder":"agy"}`, http.StatusBadRequest},
		"malformed json":   {`{`, http.StatusBadRequest},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			s.putModelSettings(rec, httptest.NewRequest(http.MethodPut, "/api/settings/models", strings.NewReader(tc.body)))
			if rec.Code != tc.code {
				t.Errorf("status = %d, want %d (body %s)", rec.Code, tc.code, rec.Body.String())
			}
		})
	}
}

// PUT goes through the same Host/Origin guard as every mutating route.
func TestModelSettingsPutIsOriginGuarded(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	handler := withRequestGuards("127.0.0.1", "55492", http.HandlerFunc((&Server{}).putModelSettings))
	const body = `{"defaultProvider":"agy"}`

	cases := map[string]struct {
		origin string
		code   int
	}{
		"same origin":  {"http://127.0.0.1:55492", http.StatusOK},
		"localhost":    {"http://localhost:55492", http.StatusOK},
		"cross origin": {"http://evil.example", http.StatusForbidden},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPut, "/api/settings/models", strings.NewReader(body))
			req.Host = "127.0.0.1:55492"
			req.Header.Set("Origin", tc.origin)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != tc.code {
				t.Errorf("status = %d, want %d (body %s)", rec.Code, tc.code, rec.Body.String())
			}
		})
	}
}
