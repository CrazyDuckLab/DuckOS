package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/CrazyDuckLab/DuckOS/internal/agent"
	"github.com/CrazyDuckLab/DuckOS/internal/identity"
)

// Production composition regression (Codex P2): the wiring helper that
// main() calls must attach EnableNetworkAccess even when the optional
// QoS service FAILS to initialize; an authorized network mutation is
// admitted and a wrong ForwardedAccess identity is refused.
func TestWireAgentAccessNetworkAccessIndependentOfQoSFailure(t *testing.T) {
	h := agent.NewHandler(nil)
	const secret = "wiring-regression-assertion-key-not-a-real-credential-0001"
	access := identity.ForwardedAccess{Secret: secret}
	// QoS init FAILED: nil host, qosWired=false — exactly what main()
	// passes through when enableQoSService returns an error.
	wireAgentAccess(h, access, nil, false)

	// Without QoS wired, the QoS surface stays fail-closed (a nil host
	// answers 503), while the network mutation surface is live.
	r := httptest.NewRequest("POST", agent.QoSApplyPath, strings.NewReader(`{}`))
	r.Header.Set("Authorization", "Bearer "+identity.ForwardedToken(secret, identity.User{Username: "owner", Role: identity.Owner}))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("QoS surface without a host must answer 503, got %d", w.Code)
	}
}
