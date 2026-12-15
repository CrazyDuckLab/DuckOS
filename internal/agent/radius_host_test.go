package agent

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/CrazyDuckLab/DuckOS/internal/identity"
)

func TestRadiusHostConfigCycle(t *testing.T) {
	h := NewRadiusHost(t.TempDir())
	access := identity.ForwardedAccess{Secret: strings.Repeat("s", 48)}
	h.Access = access
	handler := &Handler{}
	handler.EnableRadius(h)
	token := identity.ForwardedToken(access.Secret, identity.User{Username: "owner", Role: identity.Owner})

	do := func(method, path, body, tok string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	// Empty status is honest.
	res := do(http.MethodGet, RadiusPath, "", token)
	if res.Code != 200 || !strings.Contains(res.Body.String(), `"configured":false`) {
		t.Fatalf("empty GET %d %s", res.Code, res.Body.String())
	}

	// Valid config persists and renders.
	body := `{"name":"radius-main","clients":[{"name":"ap-1","address":"10.0.0.10","secret":"{\"id\":\"r1\",\"purpose\":\"radius\"}"}],"realms":[]}`
	res = do(http.MethodPut, RadiusPath, body, token)
	if res.Code != 200 {
		t.Fatalf("PUT %d %s", res.Code, res.Body.String())
	}
	if !strings.Contains(res.Body.String(), `"renderedOk":true`) {
		t.Fatalf("rendered flag missing: %s", res.Body.String())
	}

	// The honest daemon statement is present.
	if !strings.Contains(res.Body.String(), "not part of this build") {
		t.Fatalf("daemon scope statement missing: %s", res.Body.String())
	}

	// Invalid name refused pre-exec.
	res = do(http.MethodPut, RadiusPath, `{"name":"Bad Name!"}`, token)
	if res.Code != 422 || !strings.Contains(res.Body.String(), "canonical") {
		t.Fatalf("invalid name %d %s", res.Code, res.Body.String())
	}

	// Mutations require the bearer.
	res = do(http.MethodPut, RadiusPath, body, "")
	if res.Code != 401 {
		t.Fatalf("no-token status %d", res.Code)
	}

	// Without an access seam the mutation is honestly refused.
	h2 := NewRadiusHost(t.TempDir())
	handler2 := &Handler{}
	handler2.EnableRadius(h2)
	req := httptest.NewRequest(http.MethodPut, RadiusPath, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	handler2.ServeHTTP(rec, req)
	if rec.Code != 503 {
		t.Fatalf("no-access status %d", rec.Code)
	}
}
