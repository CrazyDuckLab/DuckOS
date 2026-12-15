package engine

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestEngine_UpgradeProxy_RelaysAgentRefusal pins the honest-refusal
// contract of the upgrade proxy: a structured agent problem document
// ({"error":{"code","message"}}) becomes an *UpgradeRefusal carrying
// the agent's own status and reason, so the API layer can forward it
// verbatim instead of collapsing every refusal into a generic 503.
func TestEngine_UpgradeProxy_RelaysAgentRefusal(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"error":{"code":"stage_refused","message":"signature verification failed"}}`))
	}))
	defer srv.Close()

	e := newEngineForTest(t, srv)
	e.client.Transport = redirectHost(srv.URL)

	_, err := e.UpgradeStage(context.Background(), "", []byte(`{}`))
	var refusal *UpgradeRefusal
	if !errors.As(err, &refusal) {
		t.Fatalf("want *UpgradeRefusal, got %v", err)
	}
	if refusal.Status != http.StatusUnprocessableEntity {
		t.Fatalf("status %d want 422", refusal.Status)
	}
	if refusal.Code != "stage_refused" {
		t.Fatalf("code %q", refusal.Code)
	}
	if refusal.Message != "signature verification failed" {
		t.Fatalf("message %q", refusal.Message)
	}
}

// TestEngine_UpgradeProxy_NonProblemFailureKeepsGenericError: a
// non-JSON refusal body must not fabricate a structured refusal.
func TestEngine_UpgradeProxy_NonProblemFailureKeepsGenericError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte("boom"))
	}))
	defer srv.Close()

	e := newEngineForTest(t, srv)
	e.client.Transport = redirectHost(srv.URL)

	_, err := e.UpgradeActivate(context.Background(), "", nil)
	var refusal *UpgradeRefusal
	if errors.As(err, &refusal) {
		t.Fatalf("did not want a structured refusal, got %+v", refusal)
	}
	if err == nil {
		t.Fatal("want an error")
	}
}

// TestEngine_UpgradeProxy_SuccessPassthrough: a 200 answer is still
// returned as raw JSON bytes, unchanged, and the forwarded operator
// identity rides the Authorization header to the Agent (CA-004).
func TestEngine_UpgradeProxy_SuccessPassthrough(t *testing.T) {
	var seenAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"result":"staged"}`))
	}))
	defer srv.Close()

	e := newEngineForTest(t, srv)
	e.client.Transport = redirectHost(srv.URL)

	data, err := e.UpgradeRollback(context.Background(), "fwd-token-123", []byte(`{"reason":"x"}`))
	if err != nil {
		t.Fatalf("UpgradeRollback: %v", err)
	}
	if string(data) != `{"result":"staged"}` {
		t.Fatalf("data %s", data)
	}
	if seenAuth != "Bearer fwd-token-123" {
		t.Fatalf("the operator identity must be forwarded, got Authorization %q", seenAuth)
	}
}
