package acme

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// acmeDouble is a minimal RFC 8555 server double: directory, newNonce
// with Replay-Nonce, newAccount (embedded JWK), newOrder (Location
// order URL), authz with an http-01 challenge, challenge trigger,
// finalize, cert, revoke. Every answer carries a fresh Replay-Nonce
// so the client's badNonce path stays quiet.
type acmeDouble struct {
	accounts    int
	orders      int
	triggers    int
	revokedDER  []byte
	base        string
	chalToken   string
	orderStatus string
}

func (a *acmeDouble) handler() http.Handler {
	mux := http.NewServeMux()
	dir := func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"newNonce":"` + a.base + `/nonce","newAccount":"` + a.base + `/acct","newOrder":"` + a.base + `/order","revokeCert":"` + a.base + `/revoke","keyChange":"` + a.base + `/kc"}`))
	}
	mux.HandleFunc("/directory", dir)
	mux.HandleFunc("/nonce", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Replay-Nonce", "n0")
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("/acct", func(w http.ResponseWriter, _ *http.Request) {
		a.accounts++
		w.Header().Set("Replay-Nonce", "n1")
		w.Header().Set("Location", a.base+"/kid-"+itoaSimple(a.accounts))
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"status":"valid","contact":["mailto:ops@example.net"]}`))
	})
	mux.HandleFunc("/order", func(w http.ResponseWriter, _ *http.Request) {
		a.orders++
		w.Header().Set("Replay-Nonce", "n2")
		w.Header().Set("Location", a.base+"/order-url")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"status":"pending","authorizations":["` + a.base + `/authz"],"finalize":"` + a.base + `/fin"}`))
	})
	mux.HandleFunc("/authz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Replay-Nonce", "n3")
		_, _ = w.Write([]byte(`{"status":"pending","identifier":{"type":"dns","value":"router.example.net"},"challenges":[{"type":"http-01","url":"` + a.base + `/chal","token":"` + a.chalToken + `"}]}`))
	})
	mux.HandleFunc("/chal", func(w http.ResponseWriter, _ *http.Request) {
		a.triggers++
		w.Header().Set("Replay-Nonce", "n4")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"type":"http-01","url":"` + a.base + `/chal","token":"` + a.chalToken + `","status":"valid"}`))
	})
	mux.HandleFunc("/fin", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Replay-Nonce", "n5")
		_, _ = w.Write([]byte(`{"status":"processing","finalize":"` + a.base + `/fin"}`))
	})
	// GET on the order URL answers the polled status.
	mux.HandleFunc("/order-url", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Replay-Nonce", "n5b")
		_, _ = w.Write([]byte(`{"status":"` + a.orderStatus + `","certificate":"` + a.base + `/cert"}`))
	})
	mux.HandleFunc("/cert", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Replay-Nonce", "n6")
		_, _ = w.Write([]byte("-----BEGIN CERTIFICATE-----\nTEST\n-----END CERTIFICATE-----\n"))
	})
	mux.HandleFunc("/revoke", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Replay-Nonce", "n7")
		// The certificate arrives inside the JWS envelope: decode the
		// flattened JWS, then the base64url payload, then the §7.6
		// body.
		var env struct {
			Payload string `json:"payload"`
		}
		raw, _ := io.ReadAll(io.LimitReader(r.Body, 64<<10))
		if json.Unmarshal(raw, &env) == nil && env.Payload != "" {
			if payload, err := base64.RawURLEncoding.DecodeString(env.Payload); err == nil {
				var body struct {
					Certificate string `json:"certificate"`
				}
				if json.Unmarshal(payload, &body) == nil {
					if der, err := base64.RawURLEncoding.DecodeString(body.Certificate); err == nil {
						a.revokedDER = der
					}
				}
			}
		}
		_, _ = w.Write([]byte(`{}`))
	})
	return mux
}

func itoaSimple(n int) string {
	if n == 0 {
		return "0"
	}
	var b [8]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

// TestHTTPTransportFullLifecycle pins the RFC 8555 wire contract
// against the server double: directory fetch, embedded-JWK account
// registration with KID capture, order creation with Location URL
// capture, authorization fetch, challenge trigger, finalize to the
// finalize URL, order poll, cert download, and a §7.6 revoke posting
// the DER to the revokeCert endpoint. The signing key never leaves
// the process.
func TestHTTPTransportFullLifecycle(t *testing.T) {
	dbl := &acmeDouble{chalToken: "tok-abc", orderStatus: "valid"}
	// The double emits directory URLs on the server's own base; the
	// base is captured once the server is listening.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if dbl.base == "" {
			dbl.base = "http://" + r.Host
		}
		dbl.handler().ServeHTTP(w, r)
	}))
	defer srv.Close()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tr := NewHTTPTransport()
	tr.SetAccountKey(key)

	// Directory fetch validates the required endpoints.
	d, err := tr.GetDirectory(srv.URL + "/directory")
	if err != nil {
		t.Fatalf("GetDirectory: %v", err)
	}
	if d.NewNonce == "" || d.NewAccount == "" || d.NewOrder == "" || d.RevokeCert == "" {
		t.Fatalf("incomplete directory: %+v", d)
	}

	// Nonce priming: NewNonce refetches the directory, gets the probe
	// base from it and HEADs the probe's /nonce.
	if err := tr.NewNonce(srv.URL + "/directory"); err != nil {
		t.Fatalf("NewNonce: %v", err)
	}

	// Account registration: embedded JWK, KID captured from Location.
	acc, err := tr.NewAccount(srv.URL+"/directory", []string{"mailto:ops@example.net"})
	if err != nil {
		t.Fatalf("NewAccount: %v", err)
	}
	if acc.Status != "valid" || tr.KID() == "" || !strings.HasPrefix(tr.KID(), "http://") {
		t.Fatalf("account %+v kid %q", acc, tr.KID())
	}
	if dbl.accounts != 1 {
		t.Fatalf("accounts = %d", dbl.accounts)
	}

	// Order creation (KID-signed); the order URL comes from Location.
	order, err := tr.NewOrder(srv.URL+"/directory", tr.KID(), []string{"router.example.net"})
	if err != nil {
		t.Fatalf("NewOrder: %v", err)
	}
	if order.URL == "" || !strings.HasPrefix(order.URL, "http://") {
		t.Fatalf("order URL must be captured from Location: %+v", order)
	}
	if len(order.AuthzURLs) != 1 || order.FinalizeURL == "" {
		t.Fatalf("order wire fields: %+v", order)
	}
	if dbl.orders != 1 {
		t.Fatalf("orders = %d", dbl.orders)
	}

	// Authorization fetch exposes the http-01 challenge with its
	// identifier (the `type` member maps to Kind).
	authz, err := tr.GetAuthorization(order.AuthzURLs[0])
	if err != nil {
		t.Fatalf("GetAuthorization: %v", err)
	}
	if len(authz.Challenges) == 0 || authz.Challenges[0].Kind != ChallengeHTTP01 || authz.Challenges[0].Token != "tok-abc" {
		t.Fatalf("authorization %+v", authz)
	}
	if authz.Identifier.Value != "router.example.net" {
		t.Fatalf("identifier: %+v", authz.Identifier)
	}

	// Key authorization: token + "." + RFC 7638 thumbprint.
	ka := tr.KeyAuthorization("tok-abc")
	if ka == "" || !strings.HasPrefix(ka, "tok-abc.") {
		t.Fatalf("key authorization %q", ka)
	}
	thumb := strings.TrimPrefix(ka, "tok-abc.")
	if thumb != JWKThumbprint(key.Public().(*ecdsa.PublicKey)) {
		t.Fatal("key authorization must bind the account thumbprint")
	}

	// Challenge trigger (POST {} to the challenge URL).
	if err := tr.TriggerChallenge(authz.Challenges[0].URL); err != nil {
		t.Fatalf("TriggerChallenge: %v", err)
	}
	if dbl.triggers != 1 {
		t.Fatalf("triggers = %d", dbl.triggers)
	}

	// Finalize posts to the finalize URL.
	order2, err := tr.FinalizeOrder(order.FinalizeURL, "csr-der-b64")
	if err != nil {
		t.Fatalf("Finalize: %v", err)
	}
	if order2.Status != "processing" {
		t.Fatalf("finalize status %q", order2.Status)
	}

	// Order poll returns the valid status and certificate URL.
	order3, err := tr.GetOrder(order.URL)
	if err != nil {
		t.Fatalf("GetOrder: %v", err)
	}
	if order3.Status != "valid" || order3.CertURL == "" {
		t.Fatalf("order poll: %+v", order3)
	}

	// Certificate download (POST-as-GET).
	cert, err := tr.DownloadCert(order3.CertURL)
	if err != nil || !strings.HasPrefix(string(cert), "-----BEGIN CERTIFICATE-----") {
		t.Fatalf("cert download %v %q", err, string(cert)[:20])
	}

	// Revoke: the DER goes to the directory's revokeCert endpoint.
	block, _ := pem.Decode(cert)
	if block == nil {
		t.Fatal("cert chain must hold a PEM block")
	}
	if err := tr.Revoke(d.RevokeCert, block.Bytes, 0); err != nil {
		t.Fatalf("Revoke: %v", err)
	}
	if len(dbl.revokedDER) == 0 || string(dbl.revokedDER) != string(block.Bytes) {
		t.Fatal("revoke must POST the certificate DER")
	}
}

// TestTransportKeyAuthorizationNeedsKey pins the honest empty answer
// when no account key is installed.
func TestTransportKeyAuthorizationNeedsKey(t *testing.T) {
	tr := NewHTTPTransport()
	if got := tr.KeyAuthorization("tok"); got != "" {
		t.Fatalf("no key: want empty, got %q", got)
	}
}
