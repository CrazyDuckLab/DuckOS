// agent/portsecurity_host.go: the port-security surface (P012).
//
// The kernel surface supports real port restriction on bridge
// ports: locked + mab flags (no new MAC learning beyond the static
// allow-list), learning, unicast flood, isolated and BPDU-guard
// flags, plus static FDB allow-entries. The privileged
// duck-link-launcher (internal/brportlaunch) applies the state; the
// zero-capability Agent owns the desired-state journal (0600) and
// reconciles it against the live bridge at apply time and on agent
// restart.
//
// IPC:
//
//	GET    /agent/v1/port-security         — desired config + live evidence
//	PUT    /agent/v1/port-security         — upsert one port entry (ConfigureNetwork)
//	DELETE /agent/v1/port-security/<port>  — remove one port entry (ConfigureNetwork)
//	POST   /agent/v1/port-security/apply   — reconcile desired → live (ConfigureNetwork)
//
// DAI (Dynamic ARP Inspection) and DHCP snooping binding enforcement
// are NOT part of this surface: the DHCP snooping binding table is
// served by the ddns/dnsmasq snoop surfaces; ARP-spoofing drop rules
// live in the nftables firewall surface. This host states that
// instead of claiming them.
package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/CrazyDuckLab/DuckOS/internal/brportlaunch"
	"github.com/CrazyDuckLab/DuckOS/internal/identity"
)

// PortSecurityPath is the Agent IPC route for the surface.
const PortSecurityPath = "/agent/v1/port-security"

// PortSecurityEntry is the desired state for one bridge port.
type PortSecurityEntry struct {
	Port string `json:"port"`
	// Flags carries the desired bridge-port flags. Only the flags
	// the launcher allow-lists are valid; "on"/"off" values.
	Flags map[string]string `json:"flags"`
	// AllowedMACs pins static FDB entries (the allow-list a locked
	// port enforces).
	AllowedMACs []string `json:"allowedMacs,omitempty"`
}

// PortSecurityConfig is the whole desired-state journal.
type PortSecurityConfig struct {
	SchemaVersion int                 `json:"schemaVersion"`
	Ports         []PortSecurityEntry `json:"ports"`
}

// PortSecurityEvidence is one live port row from the launcher.
type PortSecurityEvidence struct {
	Port     string `json:"port"`
	Master   string `json:"master,omitempty"`
	State    string `json:"state,omitempty"`
	Locked   bool   `json:"locked"`
	MAB      bool   `json:"mab"`
	Learning bool   `json:"learning"`
	Flood    bool   `json:"flood"`
	Isolated bool   `json:"isolated"`
	Guard    bool   `json:"guard"`
}

// PortSecurityStatus is the bounded GET payload.
type PortSecurityStatus struct {
	SchemaVersion int                    `json:"schemaVersion"`
	Desired       []PortSecurityEntry    `json:"desired"`
	Evidence      []PortSecurityEvidence `json:"evidence,omitempty"`
	FDB           []PortFDBEntry         `json:"fdb,omitempty"`
	// LauncherAvailable is false when the privileged launcher is
	// absent: the surface then reports desired state only and every
	// mutation is refused honestly.
	LauncherAvailable bool   `json:"launcherAvailable"`
	Reason            string `json:"reason,omitempty"`
	LastApply         string `json:"lastApply,omitempty"`
}

// PortFDBEntry is one static FDB allow-entry.
type PortFDBEntry struct {
	Port  string `json:"port"`
	MAC   string `json:"mac"`
	State string `json:"state,omitempty"`
}

// portsecLauncher is the narrow launcher contract the host uses.
// The production client (brportlaunch.Client) satisfies it; tests
// inject fakes at the same seam.
type portsecLauncher interface {
	Available() bool
	BrportShow(ctx context.Context) (string, error)
	FDBShow(ctx context.Context) (string, error)
	BrportSet(ctx context.Context, port, flag, value string) error
	FDBAdd(ctx context.Context, port, mac string) error
	FDBDel(ctx context.Context, port, mac string) error
}

// PortSecurityHost owns the surface.
type PortSecurityHost struct {
	mu        sync.Mutex
	dir       string
	client    portsecLauncher
	Access    UPnPAccess
	lastApply string
}

// NewPortSecurityHost wires the host over a state directory and the
// production launcher socket.
func NewPortSecurityHost(dir string) *PortSecurityHost {
	return &PortSecurityHost{
		dir:    dir,
		client: brportlaunch.NewClient(),
	}
}

func (h *PortSecurityHost) journalPath() string { return filepath.Join(h.dir, "port-security.json") }

func (h *PortSecurityHost) load() (PortSecurityConfig, error) {
	var cfg PortSecurityConfig
	raw, err := os.ReadFile(h.journalPath())
	if os.IsNotExist(err) {
		return PortSecurityConfig{SchemaVersion: 1, Ports: []PortSecurityEntry{}}, nil
	}
	if err != nil {
		return cfg, err
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return cfg, errors.New("port-security: journal is corrupt")
	}
	if cfg.Ports == nil {
		cfg.Ports = []PortSecurityEntry{}
	}
	return cfg, nil
}

func (h *PortSecurityHost) persist(cfg PortSecurityConfig) error {
	if err := os.MkdirAll(h.dir, 0700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(h.dir, ".portsec-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if err := tmp.Chmod(0600); err != nil {
		_ = os.Remove(name)
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(name)
		return err
	}
	return os.Rename(name, h.journalPath())
}

// ValidateEntry enforces canonical entries before persistence.
func ValidateEntry(e PortSecurityEntry) error {
	if e.Port == "" || len(e.Port) > 15 {
		return errors.New("port-security: port name is required (max 15 chars)")
	}
	for _, r := range e.Port {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '-') {
			return errors.New("port-security: port name is not canonical")
		}
	}
	if e.Flags == nil {
		return errors.New("port-security: flags object is required")
	}
	for flag, value := range e.Flags {
		if !brportlaunch.BrportFlags[flag] {
			return fmt.Errorf("port-security: flag %q is outside the managed set", flag)
		}
		if value != "on" && value != "off" {
			return errors.New("port-security: flag value must be on|off")
		}
		// Lockout guard: locking a port with an empty allow-list
		// blackholes every frame on that link. If the port ever
		// carries management traffic the operator locks themselves
		// out with no confirmation step. Require at least one allowed
		// MAC before the lock engages.
		if flag == "locked" && value == "on" && len(e.AllowedMACs) == 0 {
			return errors.New("port-security: locked=on requires at least one allowed MAC (an empty allow-list would blackhole the link)")
		}
	}
	seen := map[string]bool{}
	for _, mac := range e.AllowedMACs {
		norm, err := brportlaunch.NormalizeMAC(mac)
		if err != nil {
			return fmt.Errorf("port-security: %v", err)
		}
		if seen[norm] {
			return fmt.Errorf("port-security: duplicate mac %s", norm)
		}
		seen[norm] = true
	}
	return nil
}

// Observe collects live evidence through the launcher. Read-only.
func (h *PortSecurityHost) Observe() ([]PortSecurityEvidence, []PortFDBEntry, bool) {
	if h.client == nil || !h.client.Available() {
		return nil, nil, false
	}
	ctx := context.Background()
	out, err := h.client.BrportShow(ctx)
	if err != nil {
		return nil, nil, true
	}
	ev := parseBrportEvidence(out)
	fdbOut, err := h.client.FDBShow(ctx)
	if err != nil {
		return ev, nil, true
	}
	return ev, parseStaticFDB(fdbOut), true
}

// Apply reconciles the desired journal onto the live bridge through
// the launcher. Per-port failures are reported individually; the
// overall error is non-nil only when nothing could be applied.
//
// The reconcile is subtractive as well as additive: static FDB
// entries on managed ports that the journal no longer lists are
// removed, so an allow-list revocation (or a whole-entry DELETE)
// actually reaches the kernel instead of leaving the stale allow
// entry live.
func (h *PortSecurityHost) Apply() (map[string]string, error) {
	cfg, err := h.load()
	if err != nil {
		return nil, err
	}
	if h.client == nil || !h.client.Available() {
		return nil, errors.New("port-security: launcher is unavailable; desired state kept, nothing applied")
	}
	ctx := context.Background()
	managed := map[string]map[string]bool{}
	for _, e := range cfg.Ports {
		desired := map[string]bool{}
		for _, mac := range e.AllowedMACs {
			desired[mac] = true
		}
		managed[e.Port] = desired
	}
	// Current static FDB state on the bridge (empty when the launcher
	// cannot observe it — deletions then degrade to no-op rather than
	// mass-deleting blind).
	liveStatic := map[string][]string{}
	if fdbOut, err := h.client.FDBShow(ctx); err == nil {
		for _, entry := range parseStaticFDB(fdbOut) {
			if _, ok := managed[entry.Port]; ok {
				liveStatic[entry.Port] = append(liveStatic[entry.Port], entry.MAC)
			}
		}
	}
	results := map[string]string{}
	var failures int
	for _, e := range cfg.Ports {
		var portErrs []string
		for _, flag := range sortedFlagNames(e.Flags) {
			if err := h.client.BrportSet(ctx, e.Port, flag, e.Flags[flag]); err != nil {
				portErrs = append(portErrs, flag+": "+err.Error())
			}
		}
		for _, mac := range e.AllowedMACs {
			if err := h.client.FDBAdd(ctx, e.Port, mac); err != nil {
				portErrs = append(portErrs, mac+": "+err.Error())
			}
		}
		// Revoke: drop static entries that are live but no longer
		// desired on this port.
		desired := managed[e.Port]
		for _, mac := range liveStatic[e.Port] {
			if !desired[mac] {
				if err := h.client.FDBDel(ctx, e.Port, mac); err != nil {
					portErrs = append(portErrs, "revoke "+mac+": "+err.Error())
				}
			}
		}
		if len(portErrs) > 0 {
			failures++
			results[e.Port] = strings.Join(portErrs, "; ")
			continue
		}
		results[e.Port] = "applied"
	}
	if failures == len(cfg.Ports) && failures > 0 {
		return results, errors.New("port-security: no port could be applied")
	}
	return results, nil
}

// ReconcileOnStart re-applies the desired journal when the agent
// starts. Errors are recorded, never fatal: a missing port (bridge
// not yet up) is an honest lastApply note, not an agent failure.
func (h *PortSecurityHost) ReconcileOnStart() {
	if _, err := h.Apply(); err != nil {
		h.mu.Lock()
		h.lastApply = err.Error()
		h.mu.Unlock()
	}
}

func sortedFlagNames(flags map[string]string) []string {
	out := make([]string, 0, len(flags))
	for f := range flags {
		out = append(out, f)
	}
	sort.Strings(out)
	return out
}

// parseBrportEvidence reads the launcher's `bridge -j -d link` JSON.
func parseBrportEvidence(data string) []PortSecurityEvidence {
	var rows []map[string]any
	if err := json.Unmarshal([]byte(data), &rows); err != nil {
		return nil
	}
	out := make([]PortSecurityEvidence, 0, len(rows))
	for _, r := range rows {
		port, _ := r["ifname"].(string)
		if port == "" {
			continue
		}
		ev := PortSecurityEvidence{
			Port:     port,
			Master:   stringOr(r["master"]),
			State:    stringOr(r["state"]),
			Locked:   boolOr(r["locked"]),
			MAB:      boolOr(r["mab"]),
			Learning: boolOr(r["learning"]),
			Flood:    boolOr(r["flood"]),
			Isolated: boolOr(r["isolated"]),
			Guard:    boolOr(r["guard"]),
		}
		out = append(out, ev)
	}
	sort.Slice(out, func(i, k int) bool { return out[i].Port < out[k].Port })
	return out
}

// parseStaticFDB reads `bridge -j fdb show` and keeps the static
// (admin-pinned) entries only — the allow-list evidence.
func parseStaticFDB(data string) []PortFDBEntry {
	var rows []map[string]any
	if err := json.Unmarshal([]byte(data), &rows); err != nil {
		return nil
	}
	out := make([]PortFDBEntry, 0, len(rows))
	for _, r := range rows {
		if stringOr(r["state"]) != "static" {
			continue
		}
		out = append(out, PortFDBEntry{
			Port:  stringOr(r["ifname"]),
			MAC:   strings.ToLower(stringOr(r["mac"])),
			State: "static",
		})
	}
	sort.Slice(out, func(i, k int) bool {
		if out[i].Port != out[k].Port {
			return out[i].Port < out[k].Port
		}
		return out[i].MAC < out[k].MAC
	})
	return out
}

func stringOr(v any) string {
	s, _ := v.(string)
	return s
}

func boolOr(v any) bool {
	b, _ := v.(bool)
	return b
}

// ServePortSecurity answers the IPC routes.
func (h *PortSecurityHost) ServePortSecurity(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	path := r.URL.EscapedPath()
	switch {
	case path == PortSecurityPath && r.Method == http.MethodGet:
		cfg, err := h.load()
		if err != nil {
			problem(w, 503, "portsec_journal_unavailable")
			return
		}
		ev, fdb, avail := h.Observe()
		st := PortSecurityStatus{
			SchemaVersion:     1,
			Desired:           cfg.Ports,
			Evidence:          ev,
			FDB:               fdb,
			LauncherAvailable: avail,
		}
		if !avail {
			st.Reason = "privileged bridge-port launcher is unavailable; desired state is served, live evidence is absent"
		}
		h.mu.Lock()
		st.LastApply = h.lastApply
		h.mu.Unlock()
		writeJSONAgent(w, 200, st)
	case path == PortSecurityPath && r.Method == http.MethodPut:
		if !h.authorize(w, r) {
			return
		}
		var e PortSecurityEntry
		raw, err := readBoundedBody(r, 16<<10)
		if err != nil || json.Unmarshal(raw, &e) != nil {
			problem(w, 400, "invalid_request")
			return
		}
		if err := ValidateEntry(e); err != nil {
			writeJSONAgent(w, 422, map[string]string{"status": "refused", "reason": err.Error()})
			return
		}
		cfg, err := h.load()
		if err != nil {
			problem(w, 503, "portsec_journal_unavailable")
			return
		}
		replaced := false
		for i := range cfg.Ports {
			if cfg.Ports[i].Port == e.Port {
				cfg.Ports[i] = e
				replaced = true
				break
			}
		}
		if !replaced {
			cfg.Ports = append(cfg.Ports, e)
		}
		sort.Slice(cfg.Ports, func(i, k int) bool { return cfg.Ports[i].Port < cfg.Ports[k].Port })
		if err := h.persist(cfg); err != nil {
			problem(w, 503, "portsec_journal_unavailable")
			return
		}
		writeJSONAgent(w, 200, map[string]any{"status": "ok", "replaced": replaced})
	case strings.HasPrefix(path, PortSecurityPath+"/apply") && r.Method == http.MethodPost:
		if !h.authorize(w, r) {
			return
		}
		results, err := h.Apply()
		if err != nil {
			writeJSONAgent(w, 502, map[string]any{"status": "apply-failed", "reason": err.Error(), "results": results})
			return
		}
		h.mu.Lock()
		h.lastApply = "applied"
		h.mu.Unlock()
		writeJSONAgent(w, 200, map[string]any{"status": "ok", "results": results})
	default:
		if r.Method == http.MethodDelete && strings.HasPrefix(path, PortSecurityPath+"/") {
			if !h.authorize(w, r) {
				return
			}
			port := strings.TrimPrefix(path, PortSecurityPath+"/")
			cfg, err := h.load()
			if err != nil {
				problem(w, 503, "portsec_journal_unavailable")
				return
			}
			kept := cfg.Ports[:0]
			removed := false
			for _, e := range cfg.Ports {
				if e.Port == port {
					removed = true
					continue
				}
				kept = append(kept, e)
			}
			if !removed {
				problem(w, 404, "portsec_entry_not_found")
				return
			}
			cfg.Ports = kept
			if err := h.persist(cfg); err != nil {
				problem(w, 503, "portsec_journal_unavailable")
				return
			}
			// The kernel must follow the journal: reconcile right
			// away so the removed entry's static FDB record (and
			// flags) do not survive on the bridge. The journal is
			// already updated — an apply failure is reported, not
			// silently swallowed.
			results, applyErr := h.Apply()
			resp := map[string]any{"status": "ok"}
			if applyErr != nil {
				resp["reconcile"] = "failed"
				resp["reason"] = applyErr.Error()
				resp["results"] = results
			}
			writeJSONAgent(w, 200, resp)
			return
		}
		problem(w, 404, "unknown_operation")
	}
}

func (h *PortSecurityHost) authorize(w http.ResponseWriter, r *http.Request) bool {
	if h.Access == nil {
		problem(w, 503, "portsec_unauthorized_surface")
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
