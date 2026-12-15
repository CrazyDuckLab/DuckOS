// acme/acme_test.go pins the V1 ACME state machine, the RFC 7638
// thumbprint/key-authorization construction, the DNS-01 value, and
// the durable registry.
package acme

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"os"
	"strings"
	"testing"
	"time"
)

type stubDNS struct {
	created []string
	values  []string
	deleted []string
	err     error
}

func (s *stubDNS) Name() string { return "stub" }
func (s *stubDNS) CreateTXT(name, value string, ttl int) error {
	if s.err != nil {
		return s.err
	}
	s.created = append(s.created, name)
	s.values = append(s.values, value)
	return nil
}
func (s *stubDNS) DeleteTXT(name, value string) error {
	s.deleted = append(s.deleted, name)
	return nil
}

// TestJWKThumbprintRFC7638 pins the RFC 7638 §3.1 example: canonical
// JWK with lexicographic members and fixed-width coordinates, SHA-256,
// base64url. The x/y values are the RFC's example key.
func TestJWKThumbprintRFC7638(t *testing.T) {
	dec := base64.RawURLEncoding.DecodeString
	xRaw, err := dec("MKBCTNIcKUSDii11ySs3526iDZ8AiTo7Tu6KPAqv7D4")
	if err != nil {
		t.Fatal(err)
	}
	yRaw, err := dec("4Etl6SRW2YiLUrN5vfvVHuhp7x8PxltmWWlbbM4IFyM")
	if err != nil {
		t.Fatal(err)
	}
	pub := &ecdsa.PublicKey{Curve: elliptic.P256(), X: new(big.Int).SetBytes(xRaw), Y: new(big.Int).SetBytes(yRaw)}
	got := JWKThumbprint(pub)
	// RFC 7638 §3.1 example key; digest cross-checked with
	// `openssl dgst -sha256 -binary | base64url`.
	if got != "cn-I_WNMClehiVp51i_0VpOENW1upEerA8sEam5hn-s" {
		t.Fatalf("RFC 7638 thumbprint mismatch: %q", got)
	}
}

// TestJWKMapFixedWidth pins RFC 7518 §6.2.1: a leading-zero
// coordinate still encodes as exactly 32 bytes.
func TestJWKMapFixedWidth(t *testing.T) {
	xRaw := make([]byte, 32)
	xRaw[31] = 1
	yRaw := make([]byte, 32)
	yRaw[31] = 2
	pub := &ecdsa.PublicKey{Curve: elliptic.P256(), X: new(big.Int).SetBytes(xRaw), Y: new(big.Int).SetBytes(yRaw)}
	jwk := JWKMap(pub)
	for _, member := range []string{"x", "y"} {
		raw, err := base64.RawURLEncoding.DecodeString(jwk[member])
		if err != nil {
			t.Fatalf("%s decode: %v", member, err)
		}
		if len(raw) != 32 {
			t.Fatalf("%s coordinate = %d bytes, want 32", member, len(raw))
		}
	}
}

func TestKeyAuthorization(t *testing.T) {
	ka := KeyAuthorization("tok", "thumbprint-value")
	if ka != "tok.thumbprint-value" {
		t.Fatalf("key authorization must be token.thumbprint: %q", ka)
	}
}

func TestDNS01TXTValue(t *testing.T) {
	// RFC 8555 §8.4: SHA-256 of the key authorization, base64url.
	got := DNS01TXTValue("tok.thumb")
	h := sha256.Sum256([]byte("tok.thumb"))
	want := base64.RawURLEncoding.EncodeToString(h[:])
	if got != want || len(got) != 43 {
		t.Fatalf("dns-01 value %q want %q", got, want)
	}
}

func TestDNSName(t *testing.T) {
	if got := DNSName("example.com"); got != "_acme-challenge.example.com" {
		t.Fatalf("dns name: %s", got)
	}
}

func TestProviderValid(t *testing.T) {
	for _, p := range []Provider{ProviderCloudflare, ProviderHetzner, ProviderDigitalOcean, ProviderRoute53, ProviderManual} {
		if !p.Valid() {
			t.Fatalf("%s must be valid", p)
		}
	}
	if Provider("garbage").Valid() {
		t.Fatal("garbage must be invalid")
	}
}

func TestRenewalValid(t *testing.T) {
	good := Renewal{ID: "r1", Domains: []string{"example.com", "*.example.com"}, Provider: ProviderCloudflare, State: StateIdle}
	if err := good.Valid(); err != nil {
		t.Fatal(err)
	}
	bad := Renewal{ID: "r1", Domains: []string{"!!bad"}, Provider: ProviderCloudflare, State: StateIdle}
	if err := bad.Valid(); err == nil {
		t.Fatal("bad domain must fail")
	}
	noDomains := Renewal{ID: "r1", Provider: ProviderCloudflare, State: StateIdle}
	if err := noDomains.Valid(); err == nil {
		t.Fatal("missing domains must fail")
	}
	badState := Renewal{ID: "r1", Domains: []string{"example.com"}, Provider: ProviderCloudflare, State: "garbage"}
	if err := badState.Valid(); err == nil {
		t.Fatal("unknown state must fail")
	}
	revoked := Renewal{ID: "r1", Domains: []string{"example.com"}, Provider: ProviderCloudflare, State: StateRevoked}
	if err := revoked.Valid(); err != nil {
		t.Fatalf("revoked is a valid state: %v", err)
	}
}

func TestManagerAddGetList(t *testing.T) {
	m := NewManager("https://acme.test/dir", privateTempDir(t), &StubTransport{}, &stubDNS{}, time.Now)
	if err := m.Add(Renewal{ID: "r1", Domains: []string{"example.com"}, Provider: ProviderCloudflare, State: StateIdle}); err != nil {
		t.Fatal(err)
	}
	if err := m.Add(Renewal{ID: "r1", Domains: []string{"example.com"}, Provider: ProviderCloudflare, State: StateIdle}); err == nil {
		t.Fatal("duplicate must fail")
	}
	if _, ok := m.Get("r1"); !ok {
		t.Fatal("get failed")
	}
	if len(m.List()) != 1 {
		t.Fatal("list size")
	}
}

// TestManagerRenewHTTP01 walks the full lifecycle through the stub:
// account registration → order → authorization fetch → trigger →
// poll → CSR finalize → order poll → certificate download → file
// persistence with last-good promotion on the second run.
func TestManagerRenewHTTP01(t *testing.T) {
	dataDir := privateTempDir(t)
	trans := &StubTransport{Cert: []byte("-----BEGIN CERTIFICATE-----\nTEST1\n-----END CERTIFICATE-----\n")}
	m := NewManager("https://acme.test/dir", dataDir, trans, nil, time.Now)
	m.SetPolling(time.Millisecond, 5*time.Second)
	if err := m.Add(Renewal{ID: "r1", Domains: []string{"example.com"}, Provider: ProviderManual, State: StateIdle}); err != nil {
		t.Fatal(err)
	}
	res := m.Renew("r1")
	if res.State != StateIssued {
		t.Fatalf("state: %s err: %s", res.State, res.Error)
	}
	if trans.KID() != "https://acme.test/account/1" {
		t.Fatalf("account KID not installed: %q", trans.KID())
	}
	if !strings.HasPrefix(string(res.Cert), "-----BEGIN CERTIFICATE-----") {
		t.Fatal("certificate chain missing")
	}
	r, _ := m.Get("r1")
	if r.LastIssued.IsZero() || r.NextRenew.IsZero() {
		t.Fatal("issued timestamps must be set")
	}
	// Issued artifacts are real files: the cert key 0600, the chain
	// readable, and the CSR was a real DER (stub ignores it).
	if st, err := os.Stat(r.KeyPath); err != nil || st.Mode().Perm() != 0600 {
		t.Fatalf("cert key must exist as 0600: %v %v", r.KeyPath, err)
	}
	if st, err := os.Stat(r.CertPath); err != nil || st.Mode().Perm() != 0644 {
		t.Fatalf("cert chain must exist as 0644: %v %v", r.CertPath, err)
	}
	// Second run promotes the previous pair to last-known-good.
	trans.Cert = []byte("-----BEGIN CERTIFICATE-----\nTEST2\n-----END CERTIFICATE-----\n")
	res = m.Renew("r1")
	if res.State != StateIssued {
		t.Fatalf("state: %s err: %s", res.State, res.Error)
	}
	r, _ = m.Get("r1")
	if !strings.Contains(r.LastGoodCert, ".crt.lastgood") || !strings.Contains(r.LastGoodKey, ".key.lastgood") {
		t.Fatalf("last-good not promoted: %q %q", r.LastGoodCert, r.LastGoodKey)
	}
	raw, err := os.ReadFile(r.LastGoodCert)
	if err != nil || !strings.Contains(string(raw), "TEST1") {
		t.Fatalf("last-good certificate content: %v %q", err, string(raw))
	}
	// The registry survives a fresh Manager over the same dataDir.
	m2 := NewManager("https://acme.test/dir", dataDir, trans, nil, time.Now)
	if r2, ok := m2.Get("r1"); !ok || r2.State != StateIssued {
		t.Fatalf("registry must be durable: %+v %v", r2, ok)
	}
	// The account binding is reused: no second registration.
	if trans.Account.CreatedAt.IsZero() {
		t.Fatal("account must be registered")
	}
	firstAccount := trans.Account.URL
	m2.SetPolling(time.Millisecond, 5*time.Second)
	_ = m2.Renew("r1")
	if trans.Account.URL != firstAccount {
		t.Fatal("persisted account binding must be reused")
	}
}

func TestManagerRenewDNS01PublishesDigestAndCleansUp(t *testing.T) {
	dns := &stubDNS{}
	trans := &StubTransport{Cert: []byte("-----BEGIN CERTIFICATE-----\nT\n-----END CERTIFICATE-----\n")}
	trans.Authz = Authorization{
		Status:     "pending",
		Identifier: Identifier{Type: "dns", Value: "example.com"},
		Challenges: []Challenge{{URL: "https://acme.test/chal/1", Kind: ChallengeDNS01, Token: "tok-1", Status: "pending"}},
	}
	m := NewManager("https://acme.test/dir", "", trans, dns, time.Now)
	m.SetPolling(time.Millisecond, 5*time.Second)
	m.Add(Renewal{ID: "r1", Domains: []string{"example.com"}, Provider: ProviderCloudflare, State: StateIdle})
	res := m.Renew("r1")
	if res.State != StateIssued {
		t.Fatalf("state: %s err: %s", res.State, res.Error)
	}
	if len(dns.created) != 1 || dns.created[0] != "_acme-challenge.example.com" {
		t.Fatalf("TXT record name: %+v", dns.created)
	}
	if len(dns.values) != 1 || len(dns.values[0]) != 43 {
		t.Fatalf("TXT value must be the 43-char sha256 digest: %+v", dns.values)
	}
	// Cleanup runs on the success path too.
	if len(dns.deleted) != 1 {
		t.Fatalf("TXT cleanup: %+v", dns.deleted)
	}
}

func TestManagerRenewNoSatisfiableChallenge(t *testing.T) {
	trans := &StubTransport{SetError: errStub("transport down")}
	m := NewManager("https://acme.test/dir", "", trans, nil, time.Now)
	m.Add(Renewal{ID: "r1", Domains: []string{"example.com"}, Provider: ProviderCloudflare, State: StateIdle})
	res := m.Renew("r1")
	if res.State != StateFailed {
		t.Fatalf("expected failed, got %s", res.State)
	}
}

// TestManagerRenewRequiresConfiguredDirectory pins the honest failure
// when no directory URL is wired (registry-only mode).
func TestManagerRenewRequiresConfiguredDirectory(t *testing.T) {
	m := NewManager("", "", &StubTransport{}, nil, time.Now)
	m.Add(Renewal{ID: "r1", Domains: []string{"example.com"}, Provider: ProviderManual, State: StateIdle})
	res := m.Renew("r1")
	if res.State != StateFailed || !strings.Contains(res.Error, "directory URL is not configured") {
		t.Fatalf("expected honest configuration error, got %s / %q", res.State, res.Error)
	}
}

func TestManagerRevoke(t *testing.T) {
	dataDir := privateTempDir(t)
	trans := &StubTransport{Cert: []byte("-----BEGIN CERTIFICATE-----\nAAA=\n-----END CERTIFICATE-----\n")}
	m := NewManager("https://acme.test/dir", dataDir, trans, nil, time.Now)
	m.SetPolling(time.Millisecond, 5*time.Second)
	m.Add(Renewal{ID: "r1", Domains: []string{"example.com"}, Provider: ProviderManual, State: StateIdle})
	if res := m.Renew("r1"); res.State != StateIssued {
		t.Fatalf("issue first: %s %s", res.State, res.Error)
	}
	if err := m.Revoke("r1", 0); err != nil {
		t.Fatal(err)
	}
	if !trans.RevokeCalled || len(trans.RevokeDER) == 0 {
		t.Fatal("revoke must POST the issued DER to the revokeCert endpoint")
	}
	if r, _ := m.Get("r1"); r.State != StateRevoked {
		t.Fatalf("state after revoke: %s", r.State)
	}
	if err := m.Revoke("unknown", 0); err == nil {
		t.Fatal("unknown id must fail")
	}
}

// TestMarshalStateMatchesRegistry keeps the snapshot honest.
func TestMarshalStateMatchesRegistry(t *testing.T) {
	m := NewManager("https://acme.test/dir", "", &StubTransport{}, nil, time.Now)
	m.Add(Renewal{ID: "r1", Domains: []string{"example.com"}, Provider: ProviderManual, State: StateIdle})
	m.Add(Renewal{ID: "r2", Domains: []string{"example.net"}, Provider: ProviderManual, State: StateIdle})
	raw, err := m.MarshalState()
	if err != nil {
		t.Fatal(err)
	}
	var rs []Renewal
	if err := json.Unmarshal(raw, &rs); err != nil {
		t.Fatal(err)
	}
	if len(rs) != 2 || rs[0].ID != "r1" || rs[1].ID != "r2" {
		t.Fatalf("snapshot: %+v", rs)
	}
}

func TestVerifyNoPlaintext(t *testing.T) {
	if err := VerifyNoPlaintext("hello world", []string{"secret"}); err != nil {
		t.Fatal(err)
	}
	if err := VerifyNoPlaintext("hello secret world", []string{"secret"}); err == nil {
		t.Fatal("leak must be detected")
	}
}

type errStub string

func (e errStub) Error() string { return string(e) }

// privateTempDir is t.TempDir() tightened to 0700: the durable
// registry lives through privatefile, which refuses group-writable
// state directories (t.TempDir() is 0775 on this toolchain).
func privateTempDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	return dir
}
