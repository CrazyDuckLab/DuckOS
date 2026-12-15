// agent/intca_host.go: the internal PKI surface. The intca model
// (CA, IssuedCert, CAStore with Add/Issue/Revoke/listing) existed;
// nothing exposed it. The host persists the CA store as an atomic
// 0600 journal and serves the bounded registry. Honest V1 scope:
// registry + issuance recording (the model stores issued certs —
// no live X.509 signing in this surface; the private keys stay in
// the vault by reference). ACME (external CAs) is out of scope and
// stated as such.
package agent

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sync"

	"github.com/CrazyDuckLab/DuckOS/internal/identity"
	"github.com/CrazyDuckLab/DuckOS/internal/intca"
)

// IntCAPath is the Agent IPC route for the internal PKI surface.
const IntCAPath = "/agent/v1/intca"

// intcaJournal is the persisted store shape.
type intcaJournal struct {
	SchemaVersion int                `json:"schemaVersion"`
	CAs           []intca.CA         `json:"cas"`
	Issued        []intca.IssuedCert `json:"issued"`
}

const intcaJournalSchema = 1

// IntCAHost owns the internal PKI registry.
type IntCAHost struct {
	mu     sync.Mutex
	runner chronyRunner
	path   string
	Access UPnPAccess
}

// NewIntCAHost wires the host over a state directory.
func NewIntCAHost(dir string) *IntCAHost {
	return &IntCAHost{runner: osChronyRunner{}, path: filepath.Join(dir, "intca.json")}
}

func (h *IntCAHost) load() ([]intca.CA, []intca.IssuedCert, error) {
	raw, err := h.runner.ReadFile(h.path)
	if os.IsNotExist(err) {
		return []intca.CA{}, []intca.IssuedCert{}, nil
	}
	if err != nil {
		return nil, nil, err
	}
	var j intcaJournal
	if err := json.Unmarshal(raw, &j); err != nil || j.SchemaVersion != intcaJournalSchema {
		return nil, nil, errors.New("intca: journal is corrupt")
	}
	return j.CAs, j.Issued, nil
}

func (h *IntCAHost) persist(cas []intca.CA, issued []intca.IssuedCert) error {
	j := intcaJournal{SchemaVersion: intcaJournalSchema, CAs: cas, Issued: issued}
	raw, err := json.MarshalIndent(j, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(h.path), 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(h.path), ".intca-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Chmod(0600); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	return os.Rename(name, h.path)
}

// AddCA validates and registers a CA.
func (h *IntCAHost) AddCA(c intca.CA) error {
	if err := c.Valid(); err != nil {
		return err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	cas, issued, err := h.load()
	if err != nil {
		return err
	}
	for i := range cas {
		if cas[i].Name == c.Name {
			cas[i] = c
			return h.persist(cas, issued)
		}
	}
	cas = append(cas, c)
	return h.persist(cas, issued)
}

// IssueCert validates and records an issued certificate.
func (h *IntCAHost) IssueCert(ic intca.IssuedCert) error {
	if ic.Serial == "" || ic.Subject == "" || ic.CAName == "" {
		return errors.New("intca: issued cert needs serial, subject and caName")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	cas, issued, err := h.load()
	if err != nil {
		return err
	}
	caFound := false
	for _, c := range cas {
		if c.Name == ic.CAName {
			caFound = true
			break
		}
	}
	if !caFound {
		return errors.New("intca: issuing CA is not registered")
	}
	for i := range issued {
		if issued[i].Serial == ic.Serial {
			issued[i] = ic
			return h.persist(cas, issued)
		}
	}
	issued = append(issued, ic)
	return h.persist(cas, issued)
}

// RevokeCert marks one certificate revoked.
func (h *IntCAHost) RevokeCert(serial string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	cas, issued, err := h.load()
	if err != nil {
		return err
	}
	for i := range issued {
		if issued[i].Serial == serial {
			issued[i].Revoked = true
			return h.persist(cas, issued)
		}
	}
	return errors.New("intca: serial is not issued")
}

// Status is the bounded IPC payload.
type IntCAStatus struct {
	SchemaVersion int                `json:"schemaVersion"`
	CAs           []intca.CA         `json:"cas"`
	Issued        []intca.IssuedCert `json:"issued"`
	// SigningImplemented is honestly false in V1: this surface owns
	// the registry (CAs, issued records, revocation) — live X.509
	// signing is not part of it, and the page states that.
	SigningImplemented bool `json:"signingImplemented"`
	// ACMEImplemented is honestly false: external ACME CAs are out
	// of scope for this surface.
	ACMEImplemented bool `json:"acmeImplemented"`
}

// ServeIntCA answers:
//
//	GET    /agent/v1/intca             — registry (Observe)
//	PUT    /agent/v1/intca/cas         — register CA (ConfigureNetwork)
//	PUT    /agent/v1/intca/issued      — record issued cert (ConfigureNetwork)
//	POST   /agent/v1/intca/revoke      — revoke by serial (ConfigureNetwork)
func (h *IntCAHost) ServeIntCA(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	authorize := func() bool {
		if h.Access == nil {
			problem(w, 503, "intca_unauthorized_surface")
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
	path := r.URL.EscapedPath()
	switch {
	case path == IntCAPath && r.Method == http.MethodGet:
		cas, issued, err := h.load()
		if err != nil {
			problem(w, 503, "intca_journal_unavailable")
			return
		}
		writeJSONAgent(w, 200, IntCAStatus{
			SchemaVersion: intcaJournalSchema, CAs: cas, Issued: issued,
			SigningImplemented: false, ACMEImplemented: false,
		})
	case path == IntCAPath+"/cas" && r.Method == http.MethodPut:
		if !authorize() {
			return
		}
		var c intca.CA
		raw, err := readBoundedBody(r, 8<<10)
		if err != nil || json.Unmarshal(raw, &c) != nil {
			problem(w, 400, "invalid_request")
			return
		}
		if err := h.AddCA(c); err != nil {
			writeJSONAgent(w, 422, map[string]string{"status": "refused", "reason": err.Error()})
			return
		}
		writeJSONAgent(w, 200, map[string]string{"status": "ok"})
	case path == IntCAPath+"/issued" && r.Method == http.MethodPut:
		if !authorize() {
			return
		}
		var ic intca.IssuedCert
		raw, err := readBoundedBody(r, 8<<10)
		if err != nil || json.Unmarshal(raw, &ic) != nil {
			problem(w, 400, "invalid_request")
			return
		}
		if err := h.IssueCert(ic); err != nil {
			writeJSONAgent(w, 422, map[string]string{"status": "refused", "reason": err.Error()})
			return
		}
		writeJSONAgent(w, 200, map[string]string{"status": "ok"})
	case path == IntCAPath+"/revoke" && r.Method == http.MethodPost:
		if !authorize() {
			return
		}
		var body struct {
			Serial string `json:"serial"`
		}
		raw, err := readBoundedBody(r, 4<<10)
		if err != nil || json.Unmarshal(raw, &body) != nil || body.Serial == "" {
			problem(w, 400, "invalid_request")
			return
		}
		if err := h.RevokeCert(body.Serial); err != nil {
			writeJSONAgent(w, 422, map[string]string{"status": "refused", "reason": err.Error()})
			return
		}
		writeJSONAgent(w, 200, map[string]string{"status": "ok"})
	default:
		problem(w, 404, "unknown_operation")
	}
}
