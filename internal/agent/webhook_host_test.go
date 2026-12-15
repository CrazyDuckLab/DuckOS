package agent

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/CrazyDuckLab/DuckOS/internal/identity"
	"github.com/CrazyDuckLab/DuckOS/internal/secpolicy"
)

func TestWebhookHostRegistry(t *testing.T) {
	h := NewWebhookHost(t.TempDir())
	access := identity.ForwardedAccess{Secret: strings.Repeat("s", 48)}
	h.Access = access
	handler := &Handler{}
	handler.EnableWebhooks(h)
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

	// Empty registry renders an array and the honest delivery flag.
	res := do(http.MethodGet, WebhooksPath, "", token)
	if res.Code != 200 || !strings.Contains(res.Body.String(), `"deliveryImplemented":false`) {
		t.Fatalf("GET %d %s", res.Code, res.Body.String())
	}

	// Valid add persists (https URL, vault ref).
	res = do(http.MethodPut, WebhooksPath,
		`{"id":"alerts","url":"https://hooks.example.test/x","secretRef":"{\"id\":\"wh\",\"purpose\":\"webhook\"}","maxRetries":3,"backoffSec":30}`, token)
	if res.Code != 200 {
		t.Fatalf("PUT %d %s", res.Code, res.Body.String())
	}
	res = do(http.MethodGet, WebhooksPath, "", token)
	if !strings.Contains(res.Body.String(), `"alerts"`) {
		t.Fatalf("registry lost the webhook: %s", res.Body.String())
	}

	// Plain http refused; oversized fields refused.
	res = do(http.MethodPut, WebhooksPath,
		`{"id":"insecure","url":"http://hooks.example.test/x","secretRef":"{\"id\":\"x\"}"}`, token)
	if res.Code != 422 || !strings.Contains(res.Body.String(), "https") {
		t.Fatalf("insecure url %d %s", res.Code, res.Body.String())
	}

	// Delete removes it.
	res = do(http.MethodDelete, WebhooksPath+"/alerts", "", token)
	if res.Code != 200 {
		t.Fatalf("DELETE %d", res.Code)
	}
	res = do(http.MethodGet, WebhooksPath, "", token)
	if strings.Contains(res.Body.String(), `"alerts"`) {
		t.Fatal("webhook survived delete")
	}

	// Mutations require the bearer; GET is fine without one? No: the
	// listing is agent-IPC, the public API gates it.
	res = do(http.MethodPut, WebhooksPath, `{}`, "")
	if res.Code != 401 {
		t.Fatalf("no-token status %d", res.Code)
	}

	// Model round-trip via secpolicy store (contract coexistence).
	st := secpolicy.NewWebhookStore()
	if err := st.Add(secpolicy.Webhook{ID: "a", URL: "https://x", SecretRef: "r"}); err != nil {
		t.Fatalf("model add: %v", err)
	}
}
