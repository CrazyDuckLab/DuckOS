package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestAPISurfaceManifestPinsKeyRoutes: the manifest must keep the
// load-bearing routes; a route cannot silently disappear from the
// exposed surface.
func TestAPISurfaceManifestPinsKeyRoutes(t *testing.T) {
	required := map[string][]string{
		"/api/v1/overview":                {"GET"},
		"/api/v1/config (prefix)":         {"GET", "POST"},
		"/api/v1/watchdog/safe-mode/exit": {"POST"},
		"/api/v1/upgrade/activate":        {"POST"},
		"/api/v1/backup/restore":          {"POST"},
		"/api/v1/time/config":             {"PUT"},
		"/api/v1/explain":                 {"GET"},
		"/api/v1/ddns (prefix)":           {"GET", "PUT", "POST", "DELETE"},
	}
	surface := APISurface()
	byPath := map[string]APIRoute{}
	for _, r := range surface {
		byPath[r.Path] = r
		if r.Auth == "" {
			t.Fatalf("route %s has no auth classification", r.Path)
		}
	}
	for path, methods := range required {
		r, ok := byPath[path]
		if !ok {
			t.Fatalf("required route %s missing from the manifest", path)
		}
		if len(r.Methods) != len(methods) {
			t.Fatalf("route %s methods %v want %v", path, r.Methods, methods)
		}
		for i, m := range methods {
			if r.Methods[i] != m {
				t.Fatalf("route %s methods %v want %v", path, r.Methods, methods)
			}
		}
	}
	if len(surface) < 50 {
		t.Fatalf("surface suspiciously small: %d", len(surface))
	}
}

// TestAPISurfaceEndpoint serves the manifest with schemaVersion.
func TestAPISurfaceEndpoint(t *testing.T) {
	h := handler(t, &testEngine{})
	r := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/api/v1/api-surface", nil)
	r.Host = "127.0.0.1:8080"
	r.Header.Set("Origin", "http://127.0.0.1:8080")
	r.Header.Set("Authorization", "Bearer "+testToken)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("status %d body %s", w.Code, w.Body.String())
	}
	var doc struct {
		SchemaVersion string `json:"schemaVersion"`
		Routes        []struct {
			Path    string   `json:"path"`
			Methods []string `json:"methods"`
			Auth    string   `json:"auth"`
		} `json:"routes"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &doc); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if doc.SchemaVersion == "" || len(doc.Routes) < 50 {
		t.Fatalf("doc schema=%q routes=%d", doc.SchemaVersion, len(doc.Routes))
	}

	// POST refused (read-only manifest).
	r2 := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8080/api/v1/api-surface", strings.NewReader("{}"))
	r2.Host = "127.0.0.1:8080"
	r2.Header.Set("Origin", "http://127.0.0.1:8080")
	r2.Header.Set("Authorization", "Bearer "+testToken)
	w2 := httptest.NewRecorder()
	h.ServeHTTP(w2, r2)
	if w2.Code != 405 {
		t.Fatalf("POST status %d", w2.Code)
	}
}
