// agent/dhcpsnoop_host.go: the DHCP snooping / DAI enforcement
// surface. Desired state is validated (including the management
// anti-lockout gate), rendered to an atomic bridge-family nft batch,
// capability-preflighted (nft --check, precise error on unsupported
// operations) and applied through the scoped nft launcher; bindings
// refresh from the authoritative dnsmasq lease file. Readback carries
// the live drop counters.
package agent

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"

	"github.com/CrazyDuckLab/DuckOS/internal/dhcpsnoop"
	"github.com/CrazyDuckLab/DuckOS/internal/identity"
	"github.com/CrazyDuckLab/DuckOS/internal/nftlaunch"
)

// DhcpSnoopPath is the Agent IPC route for the snooping surface.
const DhcpSnoopPath = "/agent/v1/dhcp-snoop"

// DhcpSnoopHost owns the enforcement surface.
type DhcpSnoopHost struct {
	mu     sync.Mutex
	m      *dhcpsnoop.EnforcementManager
	Access UPnPAccess
	lease  string
}

// NewDhcpSnoopHost wires the host over the agent's private dir, the
// nft launcher channel and the managed dnsmasq lease file. A nil
// launcher client keeps the surface fail-closed (503) — the launcher
// binary is the only writer of bridge-family tables.
func NewDhcpSnoopHost(dir string, leaseFile string, access UPnPAccess, client *nftlaunch.Client) *DhcpSnoopHost {
	var applier dhcpsnoop.BatchApplier
	if client != nil {
		applier = &snoopApplier{client: client}
	}
	return &DhcpSnoopHost{
		m:      dhcpsnoop.NewEnforcementManager(dir, applier, leaseFile),
		Access: access,
		lease:  leaseFile,
	}
}

// snoopApplier adapts the nft launcher client to the manager transport.
type snoopApplier struct{ client *nftlaunch.Client }

func (s *snoopApplier) Check(batch []byte) error { return s.client.Check(batch) }
func (s *snoopApplier) Apply(batch []byte) error { return s.client.Apply(batch) }

func (s *snoopApplier) Ruleset(ctx context.Context) (string, error) {
	raw, err := s.client.ListRulesetJSON()
	if err != nil {
		return "", err
	}
	if len(raw) > 256<<10 {
		raw = raw[:256<<10]
	}
	return string(raw), nil
}

// SetMgmtPorts installs the anti-lockout source.
func (h *DhcpSnoopHost) SetMgmtPorts(fn func() []string) { h.m.MgmtPorts = fn }

// ReconcileOnStart re-applies the durable journal.
func (h *DhcpSnoopHost) ReconcileOnStart() { h.m.ReconcileOnStart() }

// WatchLeaseFile refreshes bindings while the agent runs.
func (h *DhcpSnoopHost) WatchLeaseFile(stop <-chan struct{}) { h.m.WatchLeaseFile(stop, 0) }

// ServeDhcpSnoop answers:
//
//	GET    /agent/v1/dhcp-snoop           — desired state + live counters (Observe)
//	PUT    /agent/v1/dhcp-snoop           — desired enforcement config (ConfigureNetwork)
//	POST   /agent/v1/dhcp-snoop/apply     — validate + preflight + commit (ConfigureNetwork)
func (h *DhcpSnoopHost) ServeDhcpSnoop(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	path := r.URL.EscapedPath()
	switch {
	case path == DhcpSnoopPath && r.Method == http.MethodGet:
		if !h.authorize(w, r, identity.Observe) {
			return
		}
		h.serveCounters(w, r)
	case path == DhcpSnoopPath && r.Method == http.MethodPut:
		if !h.authorize(w, r, identity.ConfigureNetwork) {
			return
		}
		var cfg dhcpsnoop.EnforcementConfig
		raw, err := readBoundedBody(r, 16<<10)
		if err != nil || json.Unmarshal(raw, &cfg) != nil {
			problem(w, 400, "invalid_request")
			return
		}
		if err := h.m.Apply(r.Context(), cfg); err != nil {
			writeJSONAgent(w, 422, map[string]string{"status": "refused", "reason": err.Error()})
			return
		}
		h.writeState(w, http.StatusOK)
	case path == DhcpSnoopPath+"/apply" && r.Method == http.MethodPost:
		if !h.authorize(w, r, identity.ConfigureNetwork) {
			return
		}
		cfg, err := h.m.Desired()
		if err != nil {
			writeJSONAgent(w, 503, map[string]string{"status": "journal-unavailable", "reason": err.Error()})
			return
		}
		if err := h.m.Apply(r.Context(), cfg); err != nil {
			writeJSONAgent(w, 422, map[string]string{"status": "apply-failed", "reason": err.Error()})
			return
		}
		h.writeState(w, http.StatusOK)
	default:
		problem(w, 404, "unknown_operation")
	}
}

func (h *DhcpSnoopHost) serveCounters(w http.ResponseWriter, r *http.Request) {
	counters, err := h.m.Counters(r.Context())
	if err != nil {
		writeJSONAgent(w, 503, map[string]string{"status": "readback-failed", "reason": err.Error()})
		return
	}
	desired, _ := h.m.Desired()
	writeJSONAgent(w, 200, map[string]any{
		"schemaVersion": 1,
		"desired":       desired,
		"counters":      counters,
		"leaseFile":     h.lease,
	})
}

func (h *DhcpSnoopHost) writeState(w http.ResponseWriter, status int) {
	counters, _ := h.m.Counters(context.Background())
	desired, _ := h.m.Desired()
	writeJSONAgent(w, status, map[string]any{
		"schemaVersion": 1,
		"desired":       desired,
		"counters":      counters,
	})
}

func (h *DhcpSnoopHost) authorize(w http.ResponseWriter, r *http.Request, perm identity.Permission) bool {
	if h.Access == nil {
		problem(w, 503, "dhcpsnoop_unauthorized_surface")
		return false
	}
	v := r.Header.Get("Authorization")
	if len(v) < 7 || v[:7] != "Bearer " {
		problem(w, 401, "unauthorized")
		return false
	}
	if _, err := h.Access.Authorize(v[7:], perm); err != nil {
		problem(w, 403, "forbidden")
		return false
	}
	return true
}
