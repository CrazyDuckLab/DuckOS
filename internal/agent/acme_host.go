// agent/acme_host.go: the ACME certificates surface. The internal
// acme package owns the full V1 client (orders, challenges, DNS
// providers, renewal state machine); this host exposes its Manager
// over IPC: the renewal registry (Observe), validated renewal adds,
// configuration and renewal triggers (ConfigureNetwork). After
// PUT /config the wired RFC 8555 transport runs the real lifecycle;
// HTTP-01 answers are served for the public challenge path from the
// persisted account key.
package agent

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/CrazyDuckLab/DuckOS/internal/acme"
	"github.com/CrazyDuckLab/DuckOS/internal/identity"
	"github.com/CrazyDuckLab/DuckOS/internal/privatefile"
)

// authorizeAcmeConfig gates config/renew/revoke mutations on
// ConfigureNetwork.
func (h *AcmeHost) authorizeAcmeConfig(w http.ResponseWriter, r *http.Request) bool {
	if h.Access == nil {
		problem(w, 503, "acme_unauthorized_surface")
		return false
	}
	v := r.Header.Get("Authorization")
	if len(v) < 7 || v[:7] != "Bearer " {
		problem(w, 401, "unauthorized")
		return false
	}
	if _, err := h.Access.Authorize(v[7:], identity.ConfigureNetwork); err != nil {
		problem(w, 403, "forbidden")
		return false
	}
	return true
}

// authorizeAcmeRead gates the registry GET on Observe, mirroring the
// public API's read-only classification of GET /api/v1/acme.
func (h *AcmeHost) authorizeAcmeRead(w http.ResponseWriter, r *http.Request) bool {
	if h.Access == nil {
		problem(w, 503, "acme_unauthorized_surface")
		return false
	}
	v := r.Header.Get("Authorization")
	if len(v) < 7 || v[:7] != "Bearer " {
		problem(w, 401, "unauthorized")
		return false
	}
	if _, err := h.Access.Authorize(v[7:], identity.Observe); err != nil {
		problem(w, 403, "forbidden")
		return false
	}
	return true
}

// x509ParseECPrivateKey parses SEC1/PKCS8 EC private key DER.
func x509ParseECPrivateKey(der []byte) (*ecdsa.PrivateKey, error) {
	if k, err := x509.ParseECPrivateKey(der); err == nil {
		return k, nil
	}
	anyKey, err := x509.ParsePKCS8PrivateKey(der)
	if err != nil {
		return nil, err
	}
	ecKey, ok := anyKey.(*ecdsa.PrivateKey)
	if !ok {
		return nil, errors.New("acme: account key is not ECDSA")
	}
	return ecKey, nil
}

// AcmePath is the Agent IPC route for the ACME surface.
const AcmePath = "/agent/v1/acme"

// AcmeHost owns the ACME registry surface.
type AcmeHost struct {
	mu        sync.Mutex
	m         *acme.Manager
	Access    UPnPAccess
	dir       string
	scheduler *acme.Scheduler
	manualDNS *acme.ManualDNSProvider
	alpn      *acme.ALPNResponder
	deploy    *acmeDeployer
	stop      chan struct{}
	// accountKey caches the parsed account key; reloaded at Configure.
	accountKey *ecdsa.PrivateKey
	// TransportWired states whether a live directory transport is
	// configured. False = registry-only surface (honest).
	TransportWired bool
}

// NewAcmeHost wires the host over a state directory and the peer
// authorizer. Without configuration the surface is an honest
// registry backed by the stub transport.
func NewAcmeHost(dir string, access UPnPAccess) *AcmeHost {
	manualDNS := acme.NewManualDNSProvider(filepath.Join(dir, "acme"))
	h := &AcmeHost{
		m:         acme.NewManager("", filepath.Join(dir, "acme"), &acme.StubTransport{}, manualDNS, nil),
		Access:    access,
		dir:       dir,
		manualDNS: manualDNS,
		alpn:      acme.NewALPNResponder(),
		stop:      make(chan struct{}),
	}
	h.m.SetALPNResponder(h.alpn)
	return h
}

// StartRenewalScheduler runs the automatic renewal loop until Close.
// The scheduler re-runs the real RFC 8555 lifecycle for certificates
// inside their window, with bounded retry; failures stay on the
// renewal record.
func (h *AcmeHost) StartRenewalScheduler() {
	h.mu.Lock()
	sched := acme.NewScheduler(h.m, nil)
	h.scheduler = sched
	h.mu.Unlock()
	go func() {
		sched.Run(h.stop)
	}()
}

// SetDeployRoot enables certificate deployment: after every issuance
// the live cert/key pair is copied atomically into the 0700 root.
func (h *AcmeHost) SetDeployRoot(root string) error {
	if root == "" {
		return nil
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return err
	}
	if err := privatefile.Directory(root); err != nil {
		return fmt.Errorf("acme: deploy root must be a private 0700 directory: %w", err)
	}
	h.mu.Lock()
	h.deploy = &acmeDeployer{root: root}
	h.mu.Unlock()
	h.m.SetOnIssued(func(r acme.Renewal) {
		h.mu.Lock()
		dep := h.deploy
		h.mu.Unlock()
		if dep == nil {
			return
		}
		if err := dep.deploy(r); err != nil {
			h.mu.Lock()
			m := h.m
			h.mu.Unlock()
			cur, _ := m.Get(r.ID)
			cur.LastError = "deploy: " + err.Error()
			m.PersistRenewal(cur)
		}
	})
	return nil
}

// ALPNListener serves the TLS-ALPN-01 responder on a pre-bound
// listener (systemd socket activation; the agent never binds :443).
func (h *AcmeHost) ALPNListener(ln net.Listener) {
	go func() {
		h.mu.Lock()
		alpn := h.alpn
		h.mu.Unlock()
		_ = alpn.ServeTLSOnListener(ln)
	}()
}

// acmeDeployer copies the issued pair into the private deploy root.
type acmeDeployer struct{ root string }

func (d *acmeDeployer) deploy(r acme.Renewal) error {
	if r.CertPath == "" || r.KeyPath == "" {
		return errors.New("issued files are missing")
	}
	cert, err := os.ReadFile(r.CertPath)
	if err != nil {
		return err
	}
	key, err := privatefile.Read(r.KeyPath, 32<<10)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(d.root, r.ID+".crt"), cert, 0o644); err != nil {
		return err
	}
	if err := privatefile.Write(filepath.Join(d.root, r.ID+".key"), key, 32<<10); err != nil {
		return err
	}
	return nil
}

// accountKeyPath is the persisted ES256 account key.
func (h *AcmeHost) accountKeyPath() string {
	return filepath.Join(h.dir, "acme", "account.key")
}

// loadAccountKey reads and parses the account key from disk through
// the private-file reader (0600, no symlinks, bounded).
func (h *AcmeHost) loadAccountKey() (*ecdsa.PrivateKey, error) {
	raw, err := privatefile.Read(h.accountKeyPath(), 32<<10)
	if err != nil {
		return nil, err
	}
	return x509ParseECPrivateKey(raw)
}

// ChallengeAnswer computes the HTTP-01 key authorization for a
// challenge token: token || "." || base64url(SHA-256(canonical JWK))
// — the RFC 7638 thumbprint of the account key (RFC 8555 §8.1).
// ok=false when no account key exists.
func (h *AcmeHost) ChallengeAnswer(token string) (string, bool) {
	if token == "" {
		return "", false
	}
	h.mu.Lock()
	key := h.accountKey
	h.mu.Unlock()
	if key == nil {
		var err error
		key, err = h.loadAccountKey()
		if err != nil {
			return "", false
		}
		h.mu.Lock()
		// Another Configure may have raced; either value works — both
		// parse the same file — but keep the last stored one.
		if h.accountKey == nil {
			h.accountKey = key
		}
		h.mu.Unlock()
	}
	pub, ok := key.Public().(*ecdsa.PublicKey)
	if !ok {
		return "", false
	}
	return acme.KeyAuthorization(token, acme.JWKThumbprint(pub)), true
}

// Configure wires a live ACME directory transport: generates the
// 0600 account key if absent, builds the real RFC 8555 transport and
// re-grabs the Manager over the real directory URL with the contact
// address. After configuration, TransportWired is true and Renew
// runs the real order lifecycle.
func (h *AcmeHost) Configure(directoryURL, email string) error {
	if !acme.ValidEmail(email) {
		return errors.New("acme: email is not canonical")
	}
	if !strings.HasPrefix(directoryURL, "https://") {
		return errors.New("acme: directory URL must be https")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, err := os.Stat(h.accountKeyPath()); os.IsNotExist(err) {
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			return err
		}
		der, err := x509.MarshalECPrivateKey(key)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(h.accountKeyPath()), 0700); err != nil {
			return err
		}
		if err := privatefile.Write(h.accountKeyPath(), der, 32<<10); err != nil {
			return err
		}
	}
	key, err := h.loadAccountKey()
	if err != nil {
		return err
	}
	transport := acme.NewHTTPTransport()
	transport.SetAccountKey(key)
	manager := acme.NewManager(directoryURL, filepath.Join(h.dir, "acme"), transport, nil, nil)
	manager.SetContact([]string{"mailto:" + email})
	h.m = manager
	h.accountKey = key
	h.TransportWired = true
	return nil
}

// Renew runs the full order lifecycle for one renewal id through the
// wired transport.
func (h *AcmeHost) Renew(id string) (acme.Result, error) {
	h.mu.Lock()
	m := h.m
	h.mu.Unlock()
	res := m.Renew(id)
	if res.State == acme.StateFailed {
		return res, errors.New(res.Error)
	}
	return res, nil
}

// Revoke revokes the issued certificate of one renewal.
// Close stops the renewal scheduler.
func (h *AcmeHost) Close() {
	select {
	case <-h.stop:
	default:
		close(h.stop)
	}
}

func (h *AcmeHost) Revoke(id string, reason int) error {
	h.mu.Lock()
	m := h.m
	h.mu.Unlock()
	return m.Revoke(id, reason)
}

// AcmeStatus is the bounded payload.
type AcmeStatus struct {
	SchemaVersion int            `json:"schemaVersion"`
	Renewals      []acme.Renewal `json:"renewals"`
	// TransportWired is true only after PUT /config wired a real
	// RFC 8555 directory transport.
	TransportWired bool   `json:"transportWired"`
	Reason         string `json:"reason,omitempty"`
}

// ServeAcme answers:
//
//	GET    /agent/v1/acme             — renewal registry (Observe)
//	GET    /agent/v1/acme/challenge/<token> — HTTP-01 answer (public)
//	PUT    /agent/v1/acme             — add/renewal config (ConfigureNetwork)
//	PUT    /agent/v1/acme/config      — wire the directory transport
//	POST   /agent/v1/acme/renew/<id>  — run the order lifecycle
//	POST   /agent/v1/acme/revoke/<id> — revoke the issued certificate
//	DELETE /agent/v1/acme/<id>        — remove renewal (not in V1)
func (h *AcmeHost) ServeAcme(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	path := r.URL.EscapedPath()
	switch {
	case path == AcmePath && r.Method == http.MethodGet:
		if !h.authorizeAcmeRead(w, r) {
			return
		}
		h.mu.Lock()
		st := AcmeStatus{
			SchemaVersion:  1,
			Renewals:       h.m.List(),
			TransportWired: h.TransportWired,
			Reason:         acmeReason(h.TransportWired),
		}
		h.mu.Unlock()
		writeJSONAgent(w, 200, st)
	case strings.HasPrefix(path, AcmePath+"/challenge/") && r.Method == http.MethodGet:
		// HTTP-01 answer: the key authorization for the challenge
		// token. Unauthenticated by design — the token is a public
		// value (RFC 8555 §8.1) whose answer only validates key
		// control. The CA validates the answer against the account
		// key thumbprint.
		token := strings.TrimPrefix(path, AcmePath+"/challenge/")
		answer, ok := h.ChallengeAnswer(token)
		if !ok {
			problem(w, 404, "challenge_not_found")
			return
		}
		writeJSONAgent(w, 200, map[string]string{"keyAuthorization": answer})
	case path == AcmePath+"/config" && r.Method == http.MethodPut:
		if !h.authorizeAcmeConfig(w, r) {
			return
		}
		var cfg struct {
			DirectoryURL string `json:"directoryUrl"`
			Email        string `json:"email"`
		}
		raw, err := readBoundedBody(r, 4<<10)
		if err != nil || json.Unmarshal(raw, &cfg) != nil {
			problem(w, 400, "invalid_request")
			return
		}
		if err := h.Configure(cfg.DirectoryURL, cfg.Email); err != nil {
			writeJSONAgent(w, 422, map[string]string{"status": "refused", "reason": err.Error()})
			return
		}
		h.mu.Lock()
		st := AcmeStatus{
			SchemaVersion:  1,
			Renewals:       h.m.List(),
			TransportWired: h.TransportWired,
		}
		h.mu.Unlock()
		writeJSONAgent(w, 200, st)
	case strings.HasPrefix(path, AcmePath+"/renew/") && r.Method == http.MethodPost:
		if !h.authorizeAcmeConfig(w, r) {
			return
		}
		id := strings.TrimPrefix(path, AcmePath+"/renew/")
		h.mu.Lock()
		wired := h.TransportWired
		h.mu.Unlock()
		if !wired {
			writeJSONAgent(w, 501, map[string]string{
				"status": "not_implemented",
				"reason": "no live ACME directory transport is wired; configure one first",
			})
			return
		}
		res, err := h.Renew(id)
		if err != nil {
			writeJSONAgent(w, 502, map[string]any{"status": "renew-failed", "reason": err.Error(), "result": res})
			return
		}
		writeJSONAgent(w, 200, res)
	case strings.HasPrefix(path, AcmePath+"/revoke/") && r.Method == http.MethodPost:
		if !h.authorizeAcmeConfig(w, r) {
			return
		}
		id := strings.TrimPrefix(path, AcmePath+"/revoke/")
		var req struct {
			Reason *int `json:"reason"`
		}
		raw, err := readBoundedBody(r, 1<<10)
		if err != nil || json.Unmarshal(raw, &req) != nil {
			problem(w, 400, "invalid_request")
			return
		}
		reason := 0
		if req.Reason != nil {
			reason = *req.Reason
		}
		if err := h.Revoke(id, reason); err != nil {
			writeJSONAgent(w, 502, map[string]any{"status": "revoke-failed", "reason": err.Error()})
			return
		}
		h.mu.Lock()
		st := AcmeStatus{SchemaVersion: 1, Renewals: h.m.List(), TransportWired: h.TransportWired}
		h.mu.Unlock()
		writeJSONAgent(w, 200, st)
	case path == AcmePath+"/dns-manual" && r.Method == http.MethodGet:
		if !h.authorizeAcmeRead(w, r) {
			return
		}
		h.mu.Lock()
		manual := h.manualDNS
		h.mu.Unlock()
		if manual == nil {
			problem(w, 503, "acme_unavailable")
			return
		}
		writeJSONAgent(w, 200, map[string]any{"pending": manual.Pending()})
	case path == AcmePath+"/dns-manual/confirm" && r.Method == http.MethodPost:
		if !h.authorizeAcmeConfig(w, r) {
			return
		}
		h.mu.Lock()
		manual := h.manualDNS
		h.mu.Unlock()
		if manual == nil {
			problem(w, 503, "acme_unavailable")
			return
		}
		var body struct {
			Name  string `json:"name"`
			Value string `json:"value"`
		}
		raw, err := readBoundedBody(r, 2<<10)
		if err != nil || json.Unmarshal(raw, &body) != nil || body.Name == "" {
			problem(w, 400, "invalid_request")
			return
		}
		if err := manual.ConfirmPublished(body.Name, body.Value); err != nil {
			writeJSONAgent(w, 422, map[string]string{"status": "refused", "reason": err.Error()})
			return
		}
		// Re-run the renewals parked in awaiting-dns, bounded and off
		// the request path; the registry reflects the outcome.
		h.mu.Lock()
		m := h.m
		h.mu.Unlock()
		go func() {
			for _, r := range m.List() {
				if r.State == acme.StateAwaitingDNS {
					_ = m.Renew(r.ID)
				}
			}
		}()
		writeJSONAgent(w, 200, map[string]string{"status": "ok"})
	case path == AcmePath && r.Method == http.MethodPut:
		if !h.authorizeAcmeConfig(w, r) {
			return
		}
		var renewal acme.Renewal
		raw, err := readBoundedBody(r, 8<<10)
		if err != nil || json.Unmarshal(raw, &renewal) != nil {
			problem(w, 400, "invalid_request")
			return
		}
		if renewal.ID == "" {
			// Deterministic id from the primary domain.
			if len(renewal.Domains) > 0 {
				renewal.ID = "acme-" + sanitizeAcmeID(renewal.Domains[0])
			}
		}
		renewal.State = acme.StateIdle
		h.mu.Lock()
		err = h.m.Add(renewal)
		var list []acme.Renewal
		if err == nil {
			list = h.m.List()
		}
		wired := h.TransportWired
		h.mu.Unlock()
		if err != nil {
			writeJSONAgent(w, 422, map[string]string{"status": "refused", "reason": err.Error()})
			return
		}
		writeJSONAgent(w, 200, AcmeStatus{
			SchemaVersion:  1,
			Renewals:       list,
			TransportWired: wired,
			Reason:         acmeReason(wired),
		})
	case len(path) > len(AcmePath)+1 && path[:len(AcmePath)] == AcmePath && r.Method == http.MethodDelete:
		if !h.authorizeAcmeConfig(w, r) {
			return
		}
		// V1 registry does not expose removal through the Manager;
		// state the limitation instead of pretending.
		writeJSONAgent(w, 501, map[string]string{
			"status": "not_implemented",
			"reason": "renewal removal is not exposed by the V1 manager; edit the journal out of band",
		})
	default:
		problem(w, 404, "unknown_operation")
	}
}

func acmeReason(wired bool) string {
	if wired {
		return ""
	}
	return "no live ACME directory transport is wired in this build; the surface is a validated renewal registry"
}

// sanitizeAcmeID maps a domain to a canonical renewal id fragment.
func sanitizeAcmeID(domain string) string {
	out := make([]rune, 0, len(domain))
	for _, r := range domain {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-', r == '.':
			out = append(out, r)
		case r == '*':
			out = append(out, 'x')
		default:
			out = append(out, '-')
		}
	}
	if len(out) > 48 {
		out = out[:48]
	}
	return string(out)
}
