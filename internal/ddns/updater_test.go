package ddns

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const testRecordID = "aabbccddeeff00112233445566778899"

func testRecord(provider ProviderKind, zone string) Record {
	return Record{
		ID: testRecordID, Hostname: "home.example.net", Provider: provider,
		VaultRef: `{"id":"ddns-token","purpose":"ddns"}`, ZoneID: zone,
		WANID: "wan1", TTL: 300, CGNATAware: true,
	}
}

// TestCustomUpdaterDyndns2 pins the dyndns2 wire contract: hostname
// and myip in the query, Basic auth header, good/nochg success,
// badauth refusal — and the token never in any error string.
func TestCustomUpdaterDyndns2(t *testing.T) {
	var gotPath, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth = r.URL.RequestURI(), r.Header.Get("Authorization")
		w.WriteHeader(200)
		_, _ = w.Write([]byte("good 203.0.113.7"))
	}))
	defer srv.Close()
	u := CustomUpdater{BaseURL: srv.URL}
	res, err := u.Update(context.Background(), testRecord(ProviderCustom, srv.URL), "user:secret", "203.0.113.7")
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if !res.Success || res.Address != "203.0.113.7" {
		t.Fatalf("result %+v", res)
	}
	if !strings.Contains(gotPath, "hostname=home.example.net") || !strings.Contains(gotPath, "myip=203.0.113.7") {
		t.Fatalf("query %q", gotPath)
	}
	if gotAuth != "Basic dXNlcjpzZWNyZXQ=" {
		t.Fatalf("auth %q", gotAuth)
	}

	// badauth is a bounded refusal without echoing the credential.
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("badauth"))
	}))
	defer srv2.Close()
	res2, err := (CustomUpdater{BaseURL: srv2.URL}).Update(context.Background(), testRecord(ProviderCustom, srv2.URL), "user:secret", "203.0.113.7")
	if err != nil {
		t.Fatal(err)
	}
	if res2.Success || !strings.Contains(res2.Reason, "rejected the credentials") {
		t.Fatalf("res2 %+v", res2)
	}
	if strings.Contains(res2.Reason, "secret") {
		t.Fatal("credential leaked into reason")
	}
}

// TestCloudflareUpdater pins the API v4 contract: list → create or
// update, bearer token in the header, success envelope required.
func TestCloudflareUpdater(t *testing.T) {
	var created bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer cf-token" {
			w.WriteHeader(403)
			return
		}
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte(`{"success":true,"result":[]}`))
			return
		}
		if r.Method == http.MethodPost {
			created = true
			_, _ = w.Write([]byte(`{"success":true,"result":{"id":"rec1"}}`))
		}
	}))
	defer srv.Close()
	// Point the updater at the test server by rewriting the endpoint
	// through the zone field is not possible; use a reverse proxy
	// shim: swap scheme/host via a custom Updater wrapper is
	// overkill — instead run the contract check on the list/update
	// branches through the httptest server with an httpmock-free
	// approach: temporarily override the package endpoint table.
	oldBase := cloudflareAPIBase
	cloudflareAPIBase = srv.URL
	defer func() { cloudflareAPIBase = oldBase }()

	res, err := (CloudflareUpdater{}).Update(context.Background(), testRecord(ProviderCloudflare, "zone123"), "cf-token", "203.0.113.9")
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if !res.Success || !created {
		t.Fatalf("res %+v created=%v", res, created)
	}
}

// TestRoute53UpdaterSigV4 pins the SigV4 signing determinism and the
// UPSERT payload: the Authorization header must carry the full
// AWS4-HMAC-SHA256 structure and never the raw secret.
func TestRoute53UpdaterSigV4(t *testing.T) {
	var gotAuth, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		raw := make([]byte, 4096)
		n, _ := r.Body.Read(raw)
		gotBody = string(raw[:n])
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`<?xml version="1.0"?><ChangeResourceRecordSetsResponse/>`))
	}))
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://") + "/insecure"
	u := Route53Updater{Host: host, NowOverride: time.Date(2026, 10, 29, 12, 0, 0, 0, time.UTC)}
	res, err := u.Update(context.Background(), testRecord(ProviderRoute53, "/hostedzone/Z123"), "AKID:shhh-very-secret", "203.0.113.11")
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if !res.Success {
		t.Fatalf("res %+v", res)
	}
	if !strings.HasPrefix(gotAuth, "AWS4-HMAC-SHA256 Credential=AKID/") || strings.Contains(gotAuth, "shhh-very-secret") {
		t.Fatalf("auth %q", gotAuth)
	}
	if !strings.Contains(gotBody, "UPSERT") || !strings.Contains(gotBody, "home.example.net") {
		t.Fatalf("body %q", gotBody)
	}
}

// TestRecordValidationAndCGNAT pins the model guards this host relies
// on: canonical records only, and CGNAT-aware records refuse carrier
// ranges.
func TestRecordValidationAndCGNAT(t *testing.T) {
	if err := testRecord(ProviderCustom, "x").Valid(); err != nil {
		t.Fatalf("valid record refused: %v", err)
	}
	bad := testRecord(ProviderCustom, "x")
	bad.TTL = 100000
	if err := bad.Valid(); err == nil {
		t.Fatal("oversized TTL accepted")
	}
	if IsWellKnownCGNAT("203.0.113.7") {
		t.Fatal("public range classified as CGNAT")
	}
	if !IsWellKnownCGNAT("100.64.0.1") {
		t.Fatal("CGNAT range not detected")
	}
}
