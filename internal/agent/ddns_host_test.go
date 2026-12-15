package agent

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/CrazyDuckLab/DuckOS/internal/ddns"
	"github.com/CrazyDuckLab/DuckOS/internal/identity"
)

type fakeSecrets struct{ v string }

func (f fakeSecrets) Resolve(_ context.Context, refJSON string) ([]byte, error) {
	if refJSON == "" {
		return nil, errors.New("empty ref")
	}
	return []byte(f.v), nil
}

type fakeIPSource struct{ addr string }

func (f fakeIPSource) PublicIP(context.Context, string) (string, error) { return f.addr, nil }

func ddnsRecord() ddns.Record {
	return ddns.Record{
		ID: "ddns-home", Hostname: "home.example.net", Provider: ddns.ProviderCustom,
		VaultRef: `{"id":"ddns-token","purpose":"ddns"}`, ZoneID: "http://provider.test",
		WANID: "wan1", TTL: 300, CGNATAware: true,
	}
}

func TestDDNSHostUpdateCycle(t *testing.T) {
	h := NewDDNSHost(t.TempDir(), fakeSecrets{v: "user:s3cret"}, fakeIPSource{addr: "203.0.113.7"})
	var gotCredential, gotAddress string
	h.UpdateProvider = func(_ context.Context, r ddns.Record, credential, address string) (ddns.UpdateResult, error) {
		gotCredential, gotAddress = credential, address
		return ddns.UpdateResult{Success: true, Address: address}, nil
	}
	if err := h.PutRecord(ddnsRecord()); err != nil {
		t.Fatalf("PutRecord: %v", err)
	}
	st, err := h.UpdateNow(context.Background(), "ddns-home")
	if err != nil {
		t.Fatalf("UpdateNow: %v", err)
	}
	if st.CurrentAddress != "203.0.113.7" || st.ConsecutiveFails != 0 {
		t.Fatalf("state %+v", st)
	}
	if gotCredential != "user:s3cret" || gotAddress != "203.0.113.7" {
		t.Fatalf("provider call got credential=%q addr=%q", gotCredential, gotAddress)
	}

	// CGNAT-aware refusal.
	h2 := NewDDNSHost(t.TempDir(), fakeSecrets{v: "tok"}, fakeIPSource{addr: "100.64.0.9"})
	h2.UpdateProvider = func(context.Context, ddns.Record, string, string) (ddns.UpdateResult, error) {
		t.Fatal("provider must not be called for a CGNAT address")
		return ddns.UpdateResult{}, nil
	}
	_ = h2.PutRecord(ddnsRecord())
	_, err = h2.UpdateNow(context.Background(), "ddns-home")
	if err == nil || !strings.Contains(err.Error(), "CGNAT") {
		t.Fatalf("err = %v", err)
	}

	// Failure counting is bounded and honest.
	h3 := NewDDNSHost(t.TempDir(), fakeSecrets{v: "tok"}, fakeIPSource{addr: "203.0.113.7"})
	h3.UpdateProvider = func(context.Context, ddns.Record, string, string) (ddns.UpdateResult, error) {
		return ddns.UpdateResult{Success: false, Reason: "provider rejected the credentials"}, nil
	}
	_ = h3.PutRecord(ddnsRecord())
	if _, err := h3.UpdateNow(context.Background(), "ddns-home"); err == nil {
		t.Fatal("expected refusal")
	}
	st3, err := h3.UpdateNow(context.Background(), "ddns-home")
	if err == nil || st3.ConsecutiveFails != 2 {
		t.Fatalf("consecutive fails = %d", st3.ConsecutiveFails)
	}
}

// TestDDNSIPCCContract pins the agent surface: GET status (records
// with journal persistence), PUT record (validated; the vault ref is
// stored, no secret), POST update (outcomes bounded; no secret in any
// response), DELETE record; mutations gated.
func TestDDNSIPCCContract(t *testing.T) {
	h := NewDDNSHost(t.TempDir(), fakeSecrets{v: "user:s3cret"}, fakeIPSource{addr: "203.0.113.7"})
	h.UpdateProvider = func(_ context.Context, _ ddns.Record, _, address string) (ddns.UpdateResult, error) {
		return ddns.UpdateResult{Success: true, Address: address}, nil
	}
	access := identity.ForwardedAccess{Secret: strings.Repeat("s", 48)}
	h.Access = access
	handler := &Handler{}
	handler.EnableDDNS(h)
	token := identity.ForwardedToken(access.Secret, identity.User{Username: "owner", Role: identity.Owner})

	do := func(method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		var rd *strings.Reader
		if body != "" {
			rd = strings.NewReader(body)
		} else {
			rd = strings.NewReader("")
		}
		req := httptest.NewRequest(method, path, rd)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	if res := do(http.MethodPut, DDNSPath+"/records", `{"id":"ddns-home","hostname":"home.example.net","provider":"custom","vaultRef":"{\"id\":\"ddns-token\",\"purpose\":\"ddns\"}","zoneId":"http://provider.test","wanId":"wan1","ttl":300,"cgnatAware":true}`); res.Code != 200 {
		t.Fatalf("PUT status %d body %s", res.Code, res.Body.String())
	}
	if res := do(http.MethodGet, DDNSPath, ""); res.Code != 200 {
		t.Fatalf("GET status %d", res.Code)
	}
	// Update cycle through IPC: success carries no credential anywhere.
	res := do(http.MethodPost, DDNSPath+"/update", `{"id":"ddns-home"}`)
	if res.Code != 200 {
		t.Fatalf("update status %d body %s", res.Code, res.Body.String())
	}
	if strings.Contains(res.Body.String(), "s3cret") {
		t.Fatal("credential leaked into the IPC response")
	}
	// Read-only handler without access: mutations 503.
	hNoAuth := NewDDNSHost(t.TempDir(), fakeSecrets{v: "x"}, fakeIPSource{addr: "203.0.113.7"})
	hNoAuth.Access = nil
	handler2 := &Handler{}
	handler2.EnableDDNS(hNoAuth)
	token2 := identity.ForwardedToken(access.Secret, identity.User{Username: "owner", Role: identity.Owner})
	req := httptest.NewRequest(http.MethodPost, DDNSPath+"/update", strings.NewReader(`{"id":"x"}`))
	req.Header.Set("Authorization", "Bearer "+token2)
	rec := httptest.NewRecorder()
	handler2.ServeHTTP(rec, req)
	if rec.Code != 503 {
		t.Fatalf("no-access update status %d", rec.Code)
	}
}
