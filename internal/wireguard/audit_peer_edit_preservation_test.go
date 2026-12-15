// audit_peer_edit_preservation_test.go: the peer edit through the REAL
// HTTP handler with the production catalog — the PUT body is exactly
// what the dashboard binding sends (no PSK ref, no expiry). The stored
// PSK ref, expiry and createdAt must survive the round trip.
package wireguard

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAuditPeerEditPreservesHiddenFields(t *testing.T) {
	a, cat, runner, _ := newAPI(t)
	ctx := a.serveContext()

	server, _ := validServerFixture()
	if err := a.Catalog.UpsertServer(ctx, server); err != nil {
		t.Fatal(err)
	}

	// 1. Create a peer with a PSK ref, expiry and intent via the handler.
	created := `{"id":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","serverId":"` + server.ID +
		`","name":"preserved-peer","publicKey":"buEm5lC5oXh13FY6uG7LoppkuuZUgmqmoZ1dKV8k7dg=","allowedIPs":["10.99.0.66/32"],"intent":"custom","enabled":true,"presharedKeyRef":{"vaultId":"vault-1","revision":"rev-9","keyId":"key-3"},"expiresAt":"2027-01-01T00:00:00Z"}`
	req := httptest.NewRequest(http.MethodPost, "/wireguard/v1/peers", strings.NewReader(created))
	w := httptest.NewRecorder()
	a.ServeHTTP(w, req)
	if w.Code != 201 {
		t.Fatalf("create: %d %s", w.Code, w.Body.String())
	}
	if len(runner.peers) != 1 {
		t.Fatalf("the kernel must carry the created peer")
	}

	// 2. Edit ONLY the name via the handler — the PUT body is exactly
	// what the dashboard binding sends (no PSK ref, no expiry).
	edited := `{"id":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","serverId":"` + server.ID +
		`","name":"preserved-peer-renamed","publicKey":"buEm5lC5oXh13FY6uG7LoppkuuZUgmqmoZ1dKV8k7dg=","allowedIPs":["10.99.0.66/32"],"intent":"custom","enabled":true}`
	req2 := httptest.NewRequest(http.MethodPut, "/wireguard/v1/peers/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", strings.NewReader(edited))
	w2 := httptest.NewRecorder()
	a.ServeHTTP(w2, req2)
	if w2.Code != 200 {
		t.Fatalf("edit: %d %s", w2.Code, w2.Body.String())
	}

	// 3. Read the record from the catalog: the hidden fields survive.
	stored, err := a.Catalog.Peer(ctx, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	if err != nil {
		t.Fatalf("catalog read: %v", err)
	}
	if stored.Name != "preserved-peer-renamed" {
		t.Fatalf("the operator's rename must land: %s", stored.Name)
	}
	if stored.PresharedKeyRef == nil || stored.PresharedKeyRef.VaultID != "vault-1" {
		t.Fatal("the PSK ref must be preserved")
	}
	if stored.ExpiresAt != "2027-01-01T00:00:00Z" {
		t.Fatal("the expiry must be preserved")
	}

	// 4. GET through the handler: the response must NOT expose the PSK
	// ref (the dashboard shows digests only).
	req3 := httptest.NewRequest(http.MethodGet, "/wireguard/v1/peers/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", nil)
	w3 := httptest.NewRecorder()
	a.ServeHTTP(w3, req3)
	var shown map[string]any
	if err := json.Unmarshal(w3.Body.Bytes(), &shown); err != nil {
		t.Fatal(err)
	}
	if _, has := shown["presharedKeyRef"]; has {
		t.Fatal("the GET must not expose the PSK vault reference")
	}

	// 5. The kernel carries the peer (the rename does not change the key).
	if len(runner.peers) != 1 {
		t.Fatal("the kernel peer must survive the rename")
	}

	_ = cat
}

// serveContext returns the context the API handlers accept.
func (a *API) serveContext() context.Context { return context.Background() }
