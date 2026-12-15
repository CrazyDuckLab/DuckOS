package agent

// Agent-side tests for the ACME certificates IPC surface
// (internal/agent/acme_host.go). Kernel/CA behaviour is NOT claimed
// verified here: the wired-transport paths run against refusal and
// unknown-id branches only; the live RFC 8555 lifecycle is covered
// by internal/acme tests and remains pending real qualification.

import (
	"encoding/json"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CrazyDuckLab/DuckOS/internal/acme"
	"github.com/CrazyDuckLab/DuckOS/internal/identity"
)

type acmeTestAccess struct{}

func (acmeTestAccess) Authorize(string, identity.Permission) (identity.User, error) {
	return identity.User{}, nil
}

func newAcmeTestHost(t *testing.T) *AcmeHost {
	t.Helper()
	return NewAcmeHost(t.TempDir(), acmeTestAccess{})
}

func acmeServe(t *testing.T, h *AcmeHost, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	var rdr io.Reader
	if body != "" {
		rdr = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, rdr)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer test-token")
	rec := httptest.NewRecorder()
	h.ServeAcme(rec, req)
	return rec
}

func decodeAcmeStatus(t *testing.T, rec *httptest.ResponseRecorder) AcmeStatus {
	t.Helper()
	var st AcmeStatus
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatalf("status decode: %v (%s)", err, rec.Body.String())
	}
	return st
}

// TestAcmeRegistryReadRequiresAuthorization pins the fail-closed
// read path: without a wired authorizer the registry GET is 503, with
// an Observe-capable authorizer it answers with the honest reason.
func TestAcmeRegistryReadRequiresAuthorization(t *testing.T) {
	h := NewAcmeHost(t.TempDir(), nil)
	if rec := acmeServe(t, h, "GET", AcmePath, ""); rec.Code != 503 {
		t.Fatalf("GET registry without access: %d %s", rec.Code, rec.Body.String())
	}
	h = newAcmeTestHost(t)
	rec := acmeServe(t, h, "GET", AcmePath, "")
	if rec.Code != 200 {
		t.Fatalf("GET registry: %d %s", rec.Code, rec.Body.String())
	}
	st := decodeAcmeStatus(t, rec)
	if st.SchemaVersion != 1 || st.TransportWired {
		t.Fatalf("unexpected status: %+v", st)
	}
	if st.Reason == "" {
		t.Fatalf("honest reason must be stated when no transport is wired")
	}
}

func TestAcmeRegistryAddDeterministicID(t *testing.T) {
	h := newAcmeTestHost(t)
	rec := acmeServe(t, h, "PUT", AcmePath, `{"domains":["example.org"],"provider":"manual"}`)
	if rec.Code != 200 {
		t.Fatalf("PUT registry: %d %s", rec.Code, rec.Body.String())
	}
	st := decodeAcmeStatus(t, rec)
	if len(st.Renewals) != 1 || st.Renewals[0].ID != "acme-example.org" || st.Renewals[0].State != acme.StateIdle {
		t.Fatalf("renewal not added deterministically: %+v", st.Renewals)
	}
}

func TestAcmeRegistryAddInvalidPayload400(t *testing.T) {
	h := newAcmeTestHost(t)
	if rec := acmeServe(t, h, "PUT", AcmePath, `{not-json`); rec.Code != 400 {
		t.Fatalf("invalid payload: %d %s", rec.Code, rec.Body.String())
	}
}

func TestAcmeRegistryAddRefused422(t *testing.T) {
	h := newAcmeTestHost(t)
	rec := acmeServe(t, h, "PUT", AcmePath, `{"domains":["example.org"],"provider":"nosuch"}`)
	if rec.Code != 422 {
		t.Fatalf("bad provider: %d %s", rec.Code, rec.Body.String())
	}
	var resp map[string]string
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if resp["status"] != "refused" || resp["reason"] == "" {
		t.Fatalf("refusal must state reason: %s", rec.Body.String())
	}
}

func TestAcmeMutationsWithoutAccess503(t *testing.T) {
	h := NewAcmeHost(t.TempDir(), nil)
	for _, tc := range []struct{ method, path, body string }{
		{"PUT", AcmePath, `{"domains":["example.org"],"provider":"manual"}`},
		{"PUT", AcmePath + "/config", `{"directoryUrl":"https://acme.example/directory","email":"admin@example.org"}`},
		{"POST", AcmePath + "/renew/x", ""},
	} {
		rec := acmeServe(t, h, tc.method, tc.path, tc.body)
		if rec.Code != 503 {
			t.Fatalf("%s %s without access: %d %s", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}
}

func TestAcmeConfigRefusedWithoutBearer(t *testing.T) {
	h := newAcmeTestHost(t)
	req := httptest.NewRequest("PUT", AcmePath+"/config", strings.NewReader(`{"directoryUrl":"https://acme.example/directory","email":"admin@example.org"}`))
	rec := httptest.NewRecorder()
	h.ServeAcme(rec, req)
	if rec.Code != 401 {
		t.Fatalf("config without bearer: %d %s", rec.Code, rec.Body.String())
	}
}

func TestAcmeConfigValidation(t *testing.T) {
	h := newAcmeTestHost(t)
	for name, body := range map[string]string{
		"http-url":  `{"directoryUrl":"http://acme.example/directory","email":"admin@example.org"}`,
		"bad-email": `{"directoryUrl":"https://acme.example/directory","email":"not-an-email"}`,
	} {
		rec := acmeServe(t, h, "PUT", AcmePath+"/config", body)
		if rec.Code != 422 {
			t.Fatalf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
	}
}

func TestAcmeConfigWiresTransportAndAccountKey(t *testing.T) {
	h := newAcmeTestHost(t)
	rec := acmeServe(t, h, "PUT", AcmePath+"/config", `{"directoryUrl":"https://acme.example/directory","email":"admin@example.org"}`)
	if rec.Code != 200 {
		t.Fatalf("configure: %d %s", rec.Code, rec.Body.String())
	}
	st := decodeAcmeStatus(t, rec)
	if !st.TransportWired {
		t.Fatalf("transport must be wired after configure")
	}
	raw, err := os.Stat(filepath.Join(h.dir, "acme", "account.key"))
	if err != nil {
		t.Fatalf("account key missing: %v", err)
	}
	if raw.Mode().Perm() != 0600 {
		t.Fatalf("account key must be 0600, got %v", raw.Mode().Perm())
	}
}

func TestAcmeRenewWithoutTransport501(t *testing.T) {
	h := newAcmeTestHost(t)
	rec := acmeServe(t, h, "POST", AcmePath+"/renew/acme-example.org", "")
	if rec.Code != 501 {
		t.Fatalf("renew without transport: %d %s", rec.Code, rec.Body.String())
	}
	var resp map[string]string
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if resp["status"] != "not_implemented" {
		t.Fatalf("renew without transport must be honest: %s", rec.Body.String())
	}
}

func TestAcmeRenewUnknownID502(t *testing.T) {
	h := newAcmeTestHost(t)
	if rec := acmeServe(t, h, "PUT", AcmePath+"/config", `{"directoryUrl":"https://acme.example/directory","email":"admin@example.org"}`); rec.Code != 200 {
		t.Fatalf("configure: %d %s", rec.Code, rec.Body.String())
	}
	rec := acmeServe(t, h, "POST", AcmePath+"/renew/acme-nope", "")
	if rec.Code != 502 {
		t.Fatalf("renew unknown id: %d %s", rec.Code, rec.Body.String())
	}
	var resp map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if resp["status"] != "renew-failed" || resp["reason"] != "unknown renewal id" {
		t.Fatalf("renew failure must state reason: %s", rec.Body.String())
	}
}

func TestAcmeChallengeAnswerLifecycle(t *testing.T) {
	h := newAcmeTestHost(t)
	if rec := acmeServe(t, h, "GET", AcmePath+"/challenge/tok-1", ""); rec.Code != 404 {
		t.Fatalf("challenge without account key: %d %s", rec.Code, rec.Body.String())
	}
	if rec := acmeServe(t, h, "PUT", AcmePath+"/config", `{"directoryUrl":"https://acme.example/directory","email":"admin@example.org"}`); rec.Code != 200 {
		t.Fatalf("configure: %d %s", rec.Code, rec.Body.String())
	}
	rec := acmeServe(t, h, "GET", AcmePath+"/challenge/tok-1", "")
	if rec.Code != 200 {
		t.Fatalf("challenge after configure: %d %s", rec.Code, rec.Body.String())
	}
	var resp map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("challenge decode: %v", err)
	}
	if !strings.HasPrefix(resp["keyAuthorization"], "tok-1.") {
		t.Fatalf("key authorization must bind token: %q", resp["keyAuthorization"])
	}
}

func TestAcmeDeleteHonest501(t *testing.T) {
	h := newAcmeTestHost(t)
	rec := acmeServe(t, h, "DELETE", AcmePath+"/acme-example.org", "")
	if rec.Code != 501 {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body.String())
	}
	var resp map[string]string
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if resp["status"] != "not_implemented" || resp["reason"] == "" {
		t.Fatalf("delete must state the V1 limitation: %s", rec.Body.String())
	}
}
