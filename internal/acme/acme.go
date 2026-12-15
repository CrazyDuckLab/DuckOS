// acme/acme.go: V1 ACME client. The
// package owns the typed contracts for
// the ACME order/challenge lifecycle, the
// DNS-01 provider abstraction (Cloudflare,
// Hetzner, DigitalOcean, Route53), the
// HTTP-01 challenge, the safe rotation policy,
// the renewal state machine, and the
// last-known-good retention.
//
// The V1 contract: the package implements
// the RFC 8555 order lifecycle (order →
// authorizations → challenge trigger →
// poll → CSR finalize → poll → certificate)
// over a pluggable Transport. HTTP-01 answers
// are served by the Agent host from the
// persisted account key; DNS-01 publishes
// through the provider abstraction. Real
// external qualification (Cloudflare/Hetzner/
// Route53 tokens, public CA issuance) requires
// operator-supplied credentials and remains
// EXTERNAL-PENDING.
package acme

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/privatefile"
)

// ChallengeKind is the ACME challenge type.
type ChallengeKind string

const (
	ChallengeDNS01     ChallengeKind = "dns-01"
	ChallengeHTTP01    ChallengeKind = "http-01"
	ChallengeTLSALPN01 ChallengeKind = "tls-alpn-01"
)

// Valid reports whether k is known.
func (k ChallengeKind) Valid() bool {
	switch k {
	case ChallengeDNS01, ChallengeHTTP01, ChallengeTLSALPN01:
		return true
	}
	return false
}

// DirectoryEntry is the ACME directory
// entry.
type DirectoryEntry struct {
	NewNonce   string `json:"newNonce"`
	NewAccount string `json:"newAccount"`
	NewOrder   string `json:"newOrder"`
	RevokeCert string `json:"revokeCert"`
	KeyChange  string `json:"keyChange"`
}

// Account is the ACME account record.
type Account struct {
	URL       string    `json:"url"`
	Contact   []string  `json:"contact"`
	CreatedAt time.Time `json:"createdAt"`
	Status    string    `json:"status"`
}

// Identifier is one ACME order identifier.
type Identifier struct {
	Type  string `json:"type,omitempty"`
	Value string `json:"value,omitempty"`
}

// Order is an ACME order. The JSON tags follow the RFC 8555 wire
// format (`authorizations`, `finalize`, `certificate`); URL is set
// locally from the response Location header.
type Order struct {
	URL         string    `json:"url,omitempty"`
	Domains     []string  `json:"domains,omitempty"`
	Status      string    `json:"status,omitempty"`
	CreatedAt   time.Time `json:"createdAt,omitempty"`
	Expires     time.Time `json:"expires,omitempty"`
	FinalizeURL string    `json:"finalize,omitempty"`
	CertURL     string    `json:"certificate,omitempty"`
	AuthzURLs   []string  `json:"authorizations,omitempty"`
}

// ValidEmail reports whether the supplied contact address is a
// canonical email (used for ACME account registration).
func ValidEmail(email string) bool {
	return len(email) > 3 && strings.Contains(email, "@") &&
		!strings.HasPrefix(email, "@") && !strings.HasSuffix(email, "@")
}

// Challenge is one ACME challenge. The `type` member selects the
// challenge kind on the wire (RFC 8555 §7.4).
type Challenge struct {
	URL    string        `json:"url,omitempty"`
	Kind   ChallengeKind `json:"type,omitempty"`
	Token  string        `json:"token,omitempty"`
	Status string        `json:"status,omitempty"`
}

// Authorization is one ACME authorization object (RFC 8555 §7.1.4).
type Authorization struct {
	Status     string      `json:"status,omitempty"`
	Identifier Identifier  `json:"identifier,omitempty"`
	Challenges []Challenge `json:"challenges,omitempty"`
	Expires    time.Time   `json:"expires,omitempty"`
	Wildcard   bool        `json:"wildcard,omitempty"`
}

var domainPattern = regexp.MustCompile(`^(\*\.)?([a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?\.)+[a-zA-Z]{2,}$`)

// Valid reports whether o is well-formed.
func (o Order) Valid() error {
	if len(o.Domains) == 0 {
		return errors.New("acme: at least one domain is required")
	}
	for _, d := range o.Domains {
		if !domainPattern.MatchString(d) {
			return errors.New("acme: domain is not canonical: " + d)
		}
	}
	return nil
}

// DNSProvider is the typed DNS-01 provider
// abstraction.
type DNSProvider interface {
	Name() string
	CreateTXT(name, value string, ttl int) error
	DeleteTXT(name, value string) error
}

// Transport is the HTTP transport used to
// talk to the ACME server. The interface
// lets the runtime inject a real net/http
// client or a Pebble-targeted test client.
type Transport interface {
	GetDirectory(dirURL string) (DirectoryEntry, error)
	NewNonce(dirURL string) error
	NewAccount(dirURL string, contact []string) (Account, error)
	// SetKID installs the account Key-ID used for KID-signed
	// POST-as-GET calls after registration.
	SetKID(kid string)
	KID() string
	NewOrder(dirURL, accountURL string, domains []string) (Order, error)
	GetOrder(orderURL string) (Order, error)
	GetAuthorization(authzURL string) (Authorization, error)
	TriggerChallenge(challengeURL string) error
	FinalizeOrder(finalizeURL, csrB64url string) (Order, error)
	DownloadCert(certURL string) ([]byte, error)
	// Revoke posts the DER certificate to the directory's
	// revokeCert endpoint (RFC 8555 §7.6).
	Revoke(revokeCertURL string, certDER []byte, reason int) error
}

// KeyAuthorizer is implemented by transports that hold the account
// key: the manager uses it to build DNS-01 TXT values and any other
// challenge answer derived from the key authorization.
type KeyAuthorizer interface {
	KeyAuthorization(token string) string
}

// b64url is JOSE base64url without padding (RFC 7515).
func b64url(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

// JWKThumbprint computes the RFC 7638 §3.2 thumbprint of an ES256
// public key: SHA-256 over the canonical JWK — lexicographic member
// order (crv, kty, x, y), fixed-width 32-byte base64url coordinates.
// The thumbprint — not the raw JWK JSON — is what key authorizations
// bind to (RFC 8555 §8.1).
func JWKThumbprint(pub *ecdsa.PublicKey) string {
	return b64url(jwkThumbprintSum(pub))
}

func jwkThumbprintSum(pub *ecdsa.PublicKey) []byte {
	x := make([]byte, 32)
	pub.X.FillBytes(x)
	y := make([]byte, 32)
	pub.Y.FillBytes(y)
	canon := `{"crv":"P-256","kty":"EC","x":"` + b64url(x) + `","y":"` + b64url(y) + `"}`
	h := sha256.Sum256([]byte(canon))
	return h[:]
}

// JWKMap returns the public JWK members for a JWS protected header.
// Coordinates are fixed-width (RFC 7518 §6.2.1): a leading-zero
// coordinate must still encode as 32 bytes.
func JWKMap(pub *ecdsa.PublicKey) map[string]string {
	x := make([]byte, 32)
	pub.X.FillBytes(x)
	y := make([]byte, 32)
	pub.Y.FillBytes(y)
	return map[string]string{"kty": "EC", "crv": "P-256", "x": b64url(x), "y": b64url(y)}
}

// KeyAuthorization binds the challenge token to the account key
// thumbprint (RFC 8555 §8.1): token || "." || base64url(thumbprint).
// The thumbprint input is the RFC 7638 JWK thumbprint — the token is
// never hashed.
func KeyAuthorization(token, thumbprint string) string {
	return token + "." + thumbprint
}

// DNS01TXTValue computes the DNS-01 TXT record value: the SHA-256
// digest of the key authorization, base64url-encoded (RFC 8555 §8.4).
func DNS01TXTValue(keyAuthorization string) string {
	h := sha256.Sum256([]byte(keyAuthorization))
	return b64url(h[:])
}

// DNSName returns the DNS-01 TXT record
// name for the supplied domain.
func DNSName(domain string) string {
	return "_acme-challenge." + domain
}

// Provider is the typed provider kind.
type Provider string

const (
	ProviderCloudflare   Provider = "cloudflare"
	ProviderHetzner      Provider = "hetzner"
	ProviderDigitalOcean Provider = "digitalocean"
	ProviderRoute53      Provider = "route53"
	ProviderManual       Provider = "manual"
)

// Valid reports whether p is known.
func (p Provider) Valid() bool {
	switch p {
	case ProviderCloudflare, ProviderHetzner, ProviderDigitalOcean,
		ProviderRoute53, ProviderManual:
		return true
	}
	return false
}

// RenewalState is the renewal state machine
// state.
type RenewalState string

const (
	StateIdle        RenewalState = "idle"
	StateAwaitingDNS RenewalState = "awaiting-dns"
	StateOrdering    RenewalState = "ordering"
	StateChallenge   RenewalState = "challenge"
	StateFinalize    RenewalState = "finalize"
	StateIssued      RenewalState = "issued"
	StateRevoked     RenewalState = "revoked"
	StateFailed      RenewalState = "failed"
)

// Renewal is one per-certificate renewal
// record. The last-known-good certificate
// is retained for safe rollback.
type Renewal struct {
	ID           string       `json:"id"`
	Domains      []string     `json:"domains"`
	Provider     Provider     `json:"provider"`
	State        RenewalState `json:"state"`
	LastError    string       `json:"lastError,omitempty"`
	LastIssued   time.Time    `json:"lastIssued,omitempty"`
	LastRenewed  time.Time    `json:"lastRenewed,omitempty"`
	NextRenew    time.Time    `json:"nextRenew,omitempty"`
	CertPath     string       `json:"certPath,omitempty"`
	KeyPath      string       `json:"keyPath,omitempty"`
	LastGoodCert string       `json:"lastGoodCert,omitempty"`
	LastGoodKey  string       `json:"lastGoodKey,omitempty"`
	Attempts     int          `json:"attempts"`
}

var idPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:-]{0,63}$`)

// Valid reports whether r is well-formed.
func (r Renewal) Valid() error {
	if !idPattern.MatchString(r.ID) {
		return errors.New("acme: id is not canonical")
	}
	if len(r.Domains) == 0 {
		return errors.New("acme: at least one domain is required")
	}
	for _, d := range r.Domains {
		if !domainPattern.MatchString(d) {
			return errors.New("acme: domain is not canonical: " + d)
		}
	}
	if !r.Provider.Valid() {
		return errors.New("acme: provider is unknown")
	}
	switch r.State {
	case StateIdle, StateAwaitingDNS, StateOrdering, StateChallenge,
		StateFinalize, StateIssued, StateRevoked, StateFailed:
	default:
		return errors.New("acme: state is invalid")
	}
	return nil
}

// Manager is the V1 ACME client.
// Manager is goroutine-safe.
type Manager struct {
	mu           sync.Mutex
	transport    Transport
	directoryURL string
	dataDir      string
	contact      []string
	account      *Account
	renewals     map[string]Renewal
	dns          DNSProvider
	alpn         *ALPNResponder
	onIssued     func(Renewal)
	clock        func() time.Time
	sleep        func(time.Duration)
	pollInterval time.Duration
	pollTimeout  time.Duration
}

// NewManager returns a manager wired to the supplied transport.
// directoryURL is the ACME server's directory endpoint
// (e.g. https://acme-v02.api.letsencrypt.org/directory); dataDir is
// where the renewal registry, the account binding and issued
// cert/key pairs are durably kept (empty disables persistence).
func NewManager(directoryURL, dataDir string, transport Transport, dns DNSProvider, clock func() time.Time) *Manager {
	if transport == nil {
		transport = &StubTransport{}
	}
	if clock == nil {
		clock = time.Now
	}
	m := &Manager{
		transport:    transport,
		directoryURL: directoryURL,
		dataDir:      dataDir,
		renewals:     map[string]Renewal{},
		dns:          dns,
		clock:        clock,
		sleep:        time.Sleep,
		pollInterval: 2 * time.Second,
		pollTimeout:  90 * time.Second,
	}
	m.loadDurable()
	return m
}

// SetOnIssued installs the post-issuance hook (deployment of the
// issued files). Called synchronously after the renewal record is
// persisted; hook errors are recorded as the renewal's last error
// without failing the issuance.
func (m *Manager) SetOnIssued(fn func(Renewal)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onIssued = fn
}

// SetALPNResponder attaches the TLS-ALPN-01 responder so tls-alpn-01
// challenges become satisfiable. The responder never binds ports; the
// listener arrives pre-bound (socket activation).
func (m *Manager) SetALPNResponder(r *ALPNResponder) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.alpn = r
}

// SetContact installs the account contact (e.g. mailto:...). It is
// used at account registration; an existing account binding is not
// updated (RFC 8555 account update is a separate flow).
func (m *Manager) SetContact(contact []string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.contact = contact
}

// SetPolling bounds the challenge/order poll loop; used by tests.
func (m *Manager) SetPolling(interval, timeout time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if interval > 0 {
		m.pollInterval = interval
	}
	if timeout > 0 {
		m.pollTimeout = timeout
	}
}

const (
	renewalsFileName = "renewals.json"
	accountFileName  = "account.json"
	stateFileLimit   = 1 << 20
)

// loadDurable restores the renewal registry and the account binding
// from the data directory. A corrupt registry is moved aside, never
// silently overwritten in place, and never blocks startup.
func (m *Manager) loadDurable() {
	if m.dataDir == "" {
		return
	}
	regPath := filepath.Join(m.dataDir, renewalsFileName)
	if raw, err := privatefile.Read(regPath, stateFileLimit); err == nil {
		var rs []Renewal
		if err := json.Unmarshal(raw, &rs); err == nil {
			for _, r := range rs {
				if r.Valid() == nil {
					m.renewals[r.ID] = r
				}
			}
		} else {
			_ = os.Rename(regPath, regPath+".corrupt")
		}
	}
	if raw, err := privatefile.Read(filepath.Join(m.dataDir, accountFileName), 16<<10); err == nil {
		var acc Account
		if json.Unmarshal(raw, &acc) == nil && acc.URL != "" {
			m.account = &acc
		}
	}
}

func (m *Manager) saveRenewalsLocked() {
	if m.dataDir == "" {
		return
	}
	rs := make([]Renewal, 0, len(m.renewals))
	for _, r := range m.renewals {
		rs = append(rs, r)
	}
	sort.Slice(rs, func(i, k int) bool { return rs[i].ID < rs[k].ID })
	data, err := json.Marshal(rs)
	if err != nil {
		return
	}
	_ = privatefile.Write(filepath.Join(m.dataDir, renewalsFileName), data, stateFileLimit)
}

func (m *Manager) saveAccountLocked(acc Account) {
	if m.dataDir == "" {
		return
	}
	data, err := json.Marshal(acc)
	if err != nil {
		return
	}
	_ = privatefile.Write(filepath.Join(m.dataDir, accountFileName), data, 16<<10)
}

// Add registers a renewal. The state must
// be valid; the renewal is recorded as
// StateIdle.
func (m *Manager) Add(r Renewal) error {
	if err := r.Valid(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.renewals[r.ID]; ok {
		return errors.New("acme: id already exists")
	}
	r.State = StateIdle
	m.renewals[r.ID] = r
	m.saveRenewalsLocked()
	return nil
}

// Get returns a copy of the renewal.
func (m *Manager) Get(id string) (Renewal, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.renewals[id]
	return r, ok
}

// List returns every renewal sorted by id.
func (m *Manager) List() []Renewal {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Renewal, 0, len(m.renewals))
	for _, r := range m.renewals {
		out = append(out, r)
	}
	sort.Slice(out, func(i, k int) bool { return out[i].ID < out[k].ID })
	return out
}

// Result is the per-renewal outcome.
type Result struct {
	State RenewalState `json:"state"`
	Cert  []byte       `json:"cert,omitempty"`
	Error string       `json:"error,omitempty"`
}

// Renew runs the RFC 8555 order lifecycle for one renewal: account
// binding, order, per-authorization challenge trigger and poll,
// CSR finalize, order poll, certificate download and file
// persistence. DNS-01 TXT records are cleaned up on every exit path.
func (m *Manager) Renew(id string) Result {
	m.mu.Lock()
	r, ok := m.renewals[id]
	trans := m.transport
	dirURL := m.directoryURL
	dataDir := m.dataDir
	dns := m.dns
	clock := m.clock
	sleep := m.sleep
	pollInterval, pollTimeout := m.pollInterval, m.pollTimeout
	contact := m.contact
	account := m.account
	alpn := m.alpn
	m.mu.Unlock()
	if !ok {
		return Result{State: StateFailed, Error: "unknown renewal id"}
	}
	fail := func(err error) Result {
		r.LastError = boundedErr(err)
		r.State = StateFailed
		m.mu.Lock()
		m.renewals[r.ID] = r
		m.saveRenewalsLocked()
		m.mu.Unlock()
		return Result{State: StateFailed, Error: err.Error()}
	}
	if !strings.HasPrefix(dirURL, "https://") {
		return fail(errors.New("acme: directory URL is not configured"))
	}
	r.Attempts++
	r.State = StateOrdering
	// Account binding: register once, then reuse the persisted KID.
	if account == nil || account.URL == "" {
		accContact := contact
		if len(accContact) == 0 {
			accContact = []string{"mailto:admin@" + strings.TrimPrefix(r.Domains[0], "*.")}
		}
		acc, err := trans.NewAccount(dirURL, accContact)
		if err != nil {
			return fail(err)
		}
		if acc.URL == "" {
			return fail(errors.New("acme: server did not return an account URL"))
		}
		account = &acc
		m.mu.Lock()
		m.account = account
		m.saveAccountLocked(*account)
		m.mu.Unlock()
	}
	trans.SetKID(account.URL)
	order, err := trans.NewOrder(dirURL, account.URL, r.Domains)
	if err != nil {
		return fail(err)
	}
	if order.URL == "" {
		return fail(errors.New("acme: server did not return an order URL"))
	}
	// Challenge phase. DNS-01 TXT records are always cleaned up, on
	// success and on failure.
	r.State = StateChallenge
	keyAuth, _ := trans.(KeyAuthorizer)
	type txtRecord struct{ name, value string }
	var published []txtRecord
	var alpnIdentifiers []string
	defer func() {
		if dns != nil {
			for _, rec := range published {
				_ = dns.DeleteTXT(rec.name, rec.value)
			}
		}
		for _, ident := range alpnIdentifiers {
			alpn.ClearChallenge(ident)
		}
	}()
	for _, authzURL := range order.AuthzURLs {
		authz, err := trans.GetAuthorization(authzURL)
		if err != nil {
			return fail(err)
		}
		if authz.Status == "valid" {
			continue
		}
		ch, kind, err := pickChallengeWith(authz, dns != nil, alpn != nil)
		if err != nil {
			return fail(err)
		}
		switch kind {
		case ChallengeDNS01:
			if keyAuth == nil {
				return fail(errors.New("acme: transport cannot compute challenge answers"))
			}
			value := DNS01TXTValue(keyAuth.KeyAuthorization(ch.Token))
			name := DNSName(authz.Identifier.Value)
			if err := dns.CreateTXT(name, value, 60); err != nil {
				if errors.Is(err, ErrManualPublication) {
					// The operator must publish the journalled TXT
					// record; the renewal parks in awaiting-dns and is
					// re-run after the operator confirms publication.
					r.LastError = err.Error()
					r.State = StateAwaitingDNS
					m.mu.Lock()
					m.renewals[r.ID] = r
					m.saveRenewalsLocked()
					m.mu.Unlock()
					return Result{State: StateAwaitingDNS, Error: err.Error()}
				}
				return fail(err)
			}
			published = append(published, txtRecord{name, value})
		case ChallengeTLSALPN01:
			if keyAuth == nil {
				return fail(errors.New("acme: transport cannot compute challenge answers"))
			}
			ka := keyAuth.KeyAuthorization(ch.Token)
			alpn.SetChallenge(authz.Identifier.Value, ka, 0)
			alpnIdentifiers = append(alpnIdentifiers, authz.Identifier.Value)
		case ChallengeHTTP01:
			// The Agent host serves /.well-known/acme-challenge/<token>
			// from the persisted account key; nothing to publish here.
		default:
			return fail(errors.New("acme: challenge kind is unsupported: " + string(kind)))
		}
		if err := trans.TriggerChallenge(ch.URL); err != nil {
			return fail(err)
		}
		deadline := clock().Add(pollTimeout)
		for {
			authz, err := trans.GetAuthorization(authzURL)
			if err != nil {
				return fail(err)
			}
			if authz.Status == "valid" {
				break
			}
			if authz.Status == "invalid" {
				return fail(fmt.Errorf("acme: authorization invalid for %s", authz.Identifier.Value))
			}
			if !clock().Before(deadline) {
				return fail(errors.New("acme: authorization timed out for " + authz.Identifier.Value))
			}
			sleep(pollInterval)
		}
	}
	// Finalize with a freshly generated certificate key and CSR.
	r.State = StateFinalize
	certKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return fail(err)
	}
	csrDER, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{DNSNames: r.Domains}, certKey)
	if err != nil {
		return fail(err)
	}
	finalizeURL := order.FinalizeURL
	if finalizeURL == "" {
		return fail(errors.New("acme: order carries no finalize URL"))
	}
	finalized, err := trans.FinalizeOrder(finalizeURL, b64url(csrDER))
	if err != nil {
		return fail(err)
	}
	order = finalized
	deadline := clock().Add(pollTimeout)
	for {
		if order.Status == "valid" && order.CertURL != "" {
			break
		}
		if order.Status == "invalid" {
			return fail(errors.New("acme: order finalized as invalid"))
		}
		if !clock().Before(deadline) {
			return fail(errors.New("acme: order finalization timed out"))
		}
		sleep(pollInterval)
		order, err = trans.GetOrder(order.URL)
		if err != nil {
			return fail(err)
		}
	}
	// Persist the certificate key before the chain download: a crash
	// after finalize leaves a recoverable key/URL pair instead of an
	// unusable certificate.
	liveDir := filepath.Join(dataDir, "live")
	if dataDir != "" {
		if err := os.MkdirAll(liveDir, 0700); err != nil {
			return fail(err)
		}
	}
	keyDER, err := x509.MarshalECPrivateKey(certKey)
	if err != nil {
		return fail(err)
	}
	keyPath := filepath.Join(liveDir, id+".key")
	certPath := filepath.Join(liveDir, id+".crt")
	// Promote the previously issued pair to last-known-good BEFORE
	// any live file is overwritten.
	if r.CertPath != "" && dataDir != "" {
		if rawPrev, err := os.ReadFile(r.CertPath); err == nil {
			lgCert := filepath.Join(liveDir, id+".crt.lastgood")
			if os.WriteFile(lgCert, rawPrev, 0644) == nil {
				r.LastGoodCert = lgCert
			}
			if rawPrevKey, err := privatefile.Read(r.KeyPath, 32<<10); err == nil {
				lgKey := filepath.Join(liveDir, id+".key.lastgood")
				if privatefile.Write(lgKey, rawPrevKey, 32<<10) == nil {
					r.LastGoodKey = lgKey
				}
			}
		}
	}
	if dataDir != "" {
		if err := privatefile.Write(keyPath, keyDER, 32<<10); err != nil {
			return fail(err)
		}
	}
	cert, err := trans.DownloadCert(order.CertURL)
	if err != nil {
		return fail(err)
	}
	if len(cert) == 0 {
		return fail(errors.New("acme: server returned an empty certificate chain"))
	}
	if dataDir != "" {
		if err := os.WriteFile(certPath, cert, 0644); err != nil {
			return fail(err)
		}
	}
	r.CertPath = certPath
	r.KeyPath = keyPath
	r.State = StateIssued
	r.LastIssued = clock().UTC()
	r.LastRenewed = r.LastIssued
	r.NextRenew = r.LastIssued.AddDate(0, 0, 60)
	r.LastError = ""
	m.mu.Lock()
	m.renewals[r.ID] = r
	hook := m.onIssued
	m.saveRenewalsLocked()
	m.mu.Unlock()
	if hook != nil {
		hook(r)
	}
	return Result{State: StateIssued, Cert: cert}
}

func boundedErr(err error) string {
	s := err.Error()
	if len(s) > 200 {
		s = s[:200]
	}
	return s
}

// persist stores one renewal (single-flight entry point for state
// updates outside Renew).
// PersistRenewal stores an externally-updated renewal record (used by
// post-issuance hooks to surface deployment errors).
func (m *Manager) PersistRenewal(r Renewal) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.renewals[r.ID] = r
	m.saveRenewalsLocked()
}

func (m *Manager) persist(r Renewal) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.renewals[r.ID] = r
	m.saveRenewalsLocked()
}

// Revoke revokes the renewal's issued certificate: the DER is read
// from the stored chain and POSTed to the directory's revokeCert
// endpoint (RFC 8555 §7.6). The renewal state becomes StateRevoked.
func (m *Manager) Revoke(id string, reason int) error {
	m.mu.Lock()
	trans := m.transport
	dirURL := m.directoryURL
	r, ok := m.renewals[id]
	m.mu.Unlock()
	if !ok {
		return errors.New("acme: unknown renewal id")
	}
	if r.CertPath == "" {
		return errors.New("acme: renewal has no issued certificate to revoke")
	}
	raw, err := os.ReadFile(r.CertPath)
	if err != nil {
		return fmt.Errorf("acme: read issued certificate: %w", err)
	}
	der := pemChainFirstDER(raw)
	if der == nil {
		return errors.New("acme: issued certificate holds no PEM certificate")
	}
	d, err := trans.GetDirectory(dirURL)
	if err != nil {
		return fmt.Errorf("acme: directory fetch for revocation: %w", err)
	}
	if d.RevokeCert == "" {
		return errors.New("acme: server does not advertise a revokeCert endpoint")
	}
	if err := trans.Revoke(d.RevokeCert, der, reason); err != nil {
		return err
	}
	r.State = StateRevoked
	m.persist(r)
	return nil
}

// pemChainFirstDER returns the DER of the first PEM certificate
// block in the chain.
func pemChainFirstDER(raw []byte) []byte {
	for len(raw) > 0 {
		var block *pem.Block
		block, raw = pem.Decode(raw)
		if block == nil {
			return nil
		}
		if block.Type == "CERTIFICATE" {
			return block.Bytes
		}
	}
	return nil
}

// MarshalState is a JSON snapshot of every
// renewal, sorted by id.
func (m *Manager) MarshalState() ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rs := make([]Renewal, 0, len(m.renewals))
	for _, r := range m.renewals {
		rs = append(rs, r)
	}
	sort.Slice(rs, func(i, k int) bool { return rs[i].ID < rs[k].ID })
	return json.Marshal(rs)
}

// VerifyNoPlaintext ensures the supplied
// text does not contain a known secret
// marker. The function is the cheap
// safety net for support bundles and
// log output.
func VerifyNoPlaintext(text string, secrets []string) error {
	for _, s := range secrets {
		if s != "" && strings.Contains(text, s) {
			return fmt.Errorf("acme: plaintext secret leaked: %s", s)
		}
	}
	return nil
}
