// agent/ddns_host.go: the DDNS control host. Owns the persisted
// record set (0600 journal), resolves record credentials from the
// vault at update time, runs the provider update engine, and serves
// the bounded IPC surface. Secrets never appear in argv, logs, the
// status payload, or error strings.
package agent

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/ddns"
	"github.com/CrazyDuckLab/DuckOS/internal/identity"
)

// DDNSPath is the Agent IPC route for the DDNS surface.
const DDNSPath = "/agent/v1/ddns"

// DDNSTimeout bounds one provider update.
const DDNSTimeout = 20 * time.Second

// DDNSMaxRecords bounds the record set.
const DDNSMaxRecords = 32

// SecretSource resolves a vault reference JSON string to the
// credential bytes.
type SecretSource interface {
	Resolve(ctx context.Context, refJSON string) ([]byte, error)
}

// PublicIPSource reports the current public address of a WAN id. The
// production source derives it from the WAN interface address (real
// kernel state); tests inject fakes.
type PublicIPSource interface {
	PublicIP(ctx context.Context, wanID string) (string, error)
}

// DDNSHost owns the DDNS surface.
type DDNSHost struct {
	mu      sync.Mutex
	dir     string
	secrets SecretSource
	ips     PublicIPSource
	// Access gates mutations; nil keeps the surface read-only with an
	// honest 503 on mutations.
	Access UPnPAccess
	now    func() time.Time
	states map[string]ddns.State
	// UpdateProvider executes one provider update (seam for tests).
	UpdateProvider func(ctx context.Context, r ddns.Record, credential, address string) (ddns.UpdateResult, error)
}

// NewDDNSHost wires the host over a state directory. Both seams are
// required: without credentials or an address source the surface is
// honestly unavailable.
func NewDDNSHost(dir string, secrets SecretSource, ips PublicIPSource) *DDNSHost {
	return &DDNSHost{
		dir:     dir,
		secrets: secrets,
		ips:     ips,
		now:     time.Now,
		states:  map[string]ddns.State{},
		UpdateProvider: func(ctx context.Context, r ddns.Record, credential, address string) (ddns.UpdateResult, error) {
			return updateFor(r.Provider).Update(ctx, r, credential, address)
		},
	}
}

// updateFor maps a provider kind to its real contract implementation.
func updateFor(k ddns.ProviderKind) ddns.Updater {
	switch k {
	case ddns.ProviderCloudflare:
		return ddns.CloudflareUpdater{}
	case ddns.ProviderHetzner:
		return ddns.HetznerUpdater{}
	case ddns.ProviderDigitalOcean:
		return ddns.DigitalOceanUpdater{}
	case ddns.ProviderRoute53:
		return ddns.Route53Updater{}
	default:
		return ddns.CustomUpdater{}
	}
}

type ddnsJournal struct {
	SchemaVersion int                   `json:"schemaVersion"`
	Records       []ddns.Record         `json:"records"`
	States        map[string]ddns.State `json:"states"`
	SavedAt       time.Time             `json:"savedAt"`
}

const ddnsJournalSchema = 1

func (h *DDNSHost) journalPath() string { return filepath.Join(h.dir, "ddns-records.json") }

func (h *DDNSHost) load() ([]ddns.Record, error) {
	raw, err := os.ReadFile(h.journalPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var j ddnsJournal
	if err := json.Unmarshal(raw, &j); err != nil || j.SchemaVersion != ddnsJournalSchema {
		return nil, errors.New("ddns: journal is corrupt")
	}
	for id, st := range j.States {
		h.states[id] = st
	}
	return j.Records, nil
}

func (h *DDNSHost) persist(records []ddns.Record) error {
	if err := os.MkdirAll(h.dir, 0700); err != nil {
		return err
	}
	j := ddnsJournal{SchemaVersion: ddnsJournalSchema, Records: records, SavedAt: h.now().UTC()}
	j.States = map[string]ddns.State{}
	for id, st := range h.states {
		j.States[id] = st
	}
	raw, err := json.MarshalIndent(j, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(h.dir, ".ddns-journal-*")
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
	return os.Rename(name, h.journalPath())
}

// List returns the records with their states.
func (h *DDNSHost) List() ([]ddns.Record, []ddns.State, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	records, err := h.load()
	if err != nil {
		return nil, nil, err
	}
	states := make([]ddns.State, 0, len(records))
	for _, r := range records {
		states = append(states, h.states[r.ID])
	}
	return records, states, nil
}

// PutRecord validates and persists one record. The vault reference is
// shape-checked only — secrets never travel through this surface.
func (h *DDNSHost) PutRecord(r ddns.Record) error {
	if err := r.Valid(); err != nil {
		return err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	records, err := h.load()
	if err != nil {
		return err
	}
	replaced := false
	for i := range records {
		if records[i].ID == r.ID {
			records[i] = r
			replaced = true
			break
		}
	}
	if !replaced {
		if len(records) >= DDNSMaxRecords {
			return errors.New("ddns: record limit reached")
		}
		records = append(records, r)
	}
	return h.persist(records)
}

// DeleteRecord removes one record.
func (h *DDNSHost) DeleteRecord(id string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	records, err := h.load()
	if err != nil {
		return err
	}
	out := records[:0]
	for _, r := range records {
		if r.ID != id {
			out = append(out, r)
		}
	}
	delete(h.states, id)
	return h.persist(out)
}

// UpdateNow performs one update cycle for the record: resolve the WAN
// address, resolve the credential, call the provider contract, and
// record the bounded outcome. Refusals are honest; secrets never
// surface.
func (h *DDNSHost) UpdateNow(ctx context.Context, id string) (ddns.State, error) {
	h.mu.Lock()
	records, err := h.load()
	if err != nil {
		h.mu.Unlock()
		return ddns.State{}, err
	}
	var rec *ddns.Record
	for i := range records {
		if records[i].ID == id {
			rec = &records[i]
			break
		}
	}
	if rec == nil {
		h.mu.Unlock()
		return ddns.State{}, errors.New("ddns: record is not configured")
	}
	record := *rec
	h.mu.Unlock()

	st := ddns.State{RecordID: record.ID, Hostname: record.Hostname, LastUpdate: h.now().UTC()}
	fail := func(reason string) (ddns.State, error) {
		h.mu.Lock()
		prev := h.states[record.ID]
		st.ConsecutiveFails = prev.ConsecutiveFails + 1
		st.LastError = reason
		h.states[record.ID] = st
		_ = h.persist(func() []ddns.Record {
			recs, _ := h.load()
			return recs
		}())
		h.mu.Unlock()
		return st, errors.New(reason)
	}

	addr, err := h.ips.PublicIP(ctx, record.WANID)
	if err != nil {
		return fail("public address of the WAN is unavailable")
	}
	if net.ParseIP(addr) == nil {
		return fail("public address is not a valid IP")
	}
	if record.CGNATAware && ddns.IsWellKnownCGNAT(addr) {
		return fail("detected public address is inside a CGNAT range")
	}
	st.DetectedPublic = addr

	var token []byte
	if h.secrets != nil {
		token, err = h.secrets.Resolve(ctx, record.VaultRef)
		if err != nil {
			return fail("credential resolve failed")
		}
	} else {
		return fail("credential source is not wired")
	}

	updCtx, cancel := context.WithTimeout(ctx, DDNSTimeout)
	defer cancel()
	result, err := h.UpdateProvider(updCtx, record, string(token), addr)
	for i := range token {
		token[i] = 0
	}
	if err != nil {
		return fail("provider update failed")
	}
	if !result.Success {
		return fail(result.Reason)
	}

	h.mu.Lock()
	st.CurrentAddress = result.Address
	st.LastSuccess = h.now().UTC()
	st.ConsecutiveFails = 0
	st.LastError = ""
	h.states[record.ID] = st
	_ = h.persist(func() []ddns.Record {
		recs, _ := h.load()
		return recs
	}())
	h.mu.Unlock()
	return st, nil
}

// StatusView is the bounded IPC status payload.
type StatusView struct {
	SchemaVersion int           `json:"schemaVersion"`
	Supported     bool          `json:"supported"`
	Reason        string        `json:"reason,omitempty"`
	Records       []ddns.Record `json:"records"`
	States        []ddns.State  `json:"states"`
}

// ServeDDNS answers:
//
//	GET  /agent/v1/ddns           — status (Observe)
//	PUT  /agent/v1/ddns/records   — persist one record (ConfigureNetwork)
//	POST /agent/v1/ddns/update    — run one update cycle (ConfigureNetwork)
//	DELETE /agent/v1/ddns/records/<id> — remove a record (ConfigureNetwork)
func (h *DDNSHost) ServeDDNS(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if h.secrets == nil || h.ips == nil {
		writeJSONAgent(w, 200, StatusView{SchemaVersion: 1, Reason: "credential or address source is not wired"})
		return
	}
	path := r.URL.EscapedPath()
	switch {
	case path == DDNSPath && r.Method == http.MethodGet:
		records, states, err := h.List()
		if err != nil {
			problem(w, 503, "ddns_journal_unavailable")
			return
		}
		if records == nil {
			records = []ddns.Record{}
		}
		if states == nil {
			states = []ddns.State{}
		}
		writeJSONAgent(w, 200, StatusView{SchemaVersion: 1, Supported: true, Records: records, States: states})
	case path == DDNSPath+"/records" && r.Method == http.MethodPut:
		if !h.authorizeDDNSConfig(w, r, h.Access) {
			return
		}
		var rec ddns.Record
		raw, err := readBoundedBody(r, 16<<10)
		if err != nil || json.Unmarshal(raw, &rec) != nil {
			problem(w, 400, "invalid_request")
			return
		}
		if err := h.PutRecord(rec); err != nil {
			writeJSONAgent(w, 422, map[string]string{"status": "refused", "reason": err.Error()})
			return
		}
		writeJSONAgent(w, 200, map[string]string{"status": "ok"})
	case path == DDNSPath+"/update" && r.Method == http.MethodPost:
		if !h.authorizeDDNSConfig(w, r, h.Access) {
			return
		}
		var body struct {
			ID string `json:"id"`
		}
		raw, err := readBoundedBody(r, 4<<10)
		if err != nil || json.Unmarshal(raw, &body) != nil || body.ID == "" {
			problem(w, 400, "invalid_request")
			return
		}
		st, err := h.UpdateNow(r.Context(), body.ID)
		if err != nil {
			writeJSONAgent(w, 502, map[string]any{"status": "update-failed", "reason": err.Error(), "state": st})
			return
		}
		writeJSONAgent(w, 200, st)
	case strings.HasPrefix(path, DDNSPath+"/records/") && r.Method == http.MethodDelete:
		if !h.authorizeDDNSConfig(w, r, h.Access) {
			return
		}
		id := strings.TrimPrefix(path, DDNSPath+"/records/")
		if err := h.DeleteRecord(id); err != nil {
			problem(w, 503, "ddns_journal_unavailable")
			return
		}
		writeJSONAgent(w, 200, map[string]string{"status": "ok"})
	default:
		problem(w, 404, "unknown_operation")
	}
}

// authorizeDDNSConfig gates mutations on ConfigureNetwork.
func (h *DDNSHost) authorizeDDNSConfig(w http.ResponseWriter, r *http.Request, access UPnPAccess) bool {
	if access == nil {
		problem(w, 503, "ddns_unauthorized_surface")
		return false
	}
	v := r.Header.Get("Authorization")
	if len(v) < 7 || v[:7] != "Bearer " {
		problem(w, 401, "unauthorized")
		return false
	}
	if _, err := access.Authorize(v[7:], identity.ConfigureNetwork); err != nil {
		problem(w, 403, "forbidden")
		return false
	}
	return true
}

// readBoundedBody reads at most limit bytes.
func readBoundedBody(r *http.Request, limit int64) ([]byte, error) {
	if r.ContentLength > limit {
		return nil, errors.New("payload exceeds bound")
	}
	return io.ReadAll(io.LimitReader(r.Body, limit))
}

// InterfaceAddressSource derives the public address from the WAN
// interface's actual kernel address (honest for non-NAT setups; a
// NAT'd deployment sees its private address, which the CGNAT check
// and the operator notice honestly).
type InterfaceAddressSource struct {
	// IfaceForWAN maps a WAN id to an interface name.
	IfaceForWAN func(wanID string) (string, bool)
}

func (s InterfaceAddressSource) PublicIP(_ context.Context, wanID string) (string, error) {
	iface, ok := s.IfaceForWAN(wanID)
	if !ok {
		return "", errors.New("ddns: wan is not mapped to an interface")
	}
	ifc, err := net.InterfaceByName(iface)
	if err != nil {
		return "", err
	}
	addrs, err := ifc.Addrs()
	if err != nil {
		return "", err
	}
	for _, a := range addrs {
		if ipn, ok := a.(*net.IPNet); ok && ipn.IP.To4() != nil && !ipn.IP.IsLoopback() {
			return ipn.IP.String(), nil
		}
	}
	return "", errors.New("ddns: wan interface has no IPv4 address")
}
