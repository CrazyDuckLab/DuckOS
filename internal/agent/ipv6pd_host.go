// agent/ipv6pd_host.go: the IPv6 Prefix Delegation surface. The plan
// is durable (0600 journal); delegated/withdrawn transitions come from
// the WAN DHCPv6 client lease lifecycle (or the operator for
// diagnostics); the rendered dnsmasq sections flow into the network
// Safe Apply artifacts (atomic, rollback, restart reconciliation).
package agent

import (
	"encoding/json"
	"net/http"
	"net/netip"
	"sync"

	"github.com/CrazyDuckLab/DuckOS/internal/identity"
	"github.com/CrazyDuckLab/DuckOS/internal/ipv6pd"
)

// Ipv6pdPath is the Agent IPC route for the PD surface.
const Ipv6pdPath = "/agent/v1/ipv6pd"

// Ipv6pdHost owns the PD surface.
type Ipv6pdHost struct {
	mu     sync.Mutex
	m      *ipv6pd.Manager
	Access UPnPAccess
	// LANs sources the downstream interfaces (the network journal).
	LANs func() []string
}

// NewIpv6pdHost wires the host over the private dir.
func NewIpv6pdHost(dir, leaseFile string, access UPnPAccess, lanIfaces []string) *Ipv6pdHost {
	return &Ipv6pdHost{
		m:      ipv6pd.NewManager(dir, leaseFile, lanIfaces, nil),
		Access: access,
	}
}

// SetLANs installs the canonical downstream source (RA-001). It
// forwards to the MANAGER, not to a host-local field: the automatic
// Ipv6pdService lease lifecycle and the operator /delegate surface
// must resolve the same fresh list inside the manager, before any
// allocation. A host-local callback that only /delegate reads would
// leave the automatic path on a stale (nil) list.
func (h *Ipv6pdHost) SetLANs(fn func() []string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.LANs = fn
	h.m.SetLANSource(func() ([]string, error) { return fn(), nil })
}

// Manager exposes the manager (the network renderer reads the plan).
func (h *Ipv6pdHost) Manager() *ipv6pd.Manager { return h.m }

func (h *Ipv6pdHost) authorize(w http.ResponseWriter, r *http.Request, perm identity.Permission) bool {
	if h.Access == nil {
		problem(w, 503, "ipv6pd_unauthorized_surface")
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

// ServeIpv6pd answers:
//
//	GET   /agent/v1/ipv6pd           — plan status (Observe)
//	POST  /agent/v1/ipv6pd/delegate  — consume an IA_PD lease (ConfigureNetwork)
//	POST  /agent/v1/ipv6pd/withdraw  — withdraw the plan (ConfigureNetwork)
func (h *Ipv6pdHost) ServeIpv6pd(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	switch r.URL.EscapedPath() {
	case Ipv6pdPath:
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", "GET")
			problem(w, 405, "method_not_allowed")
			return
		}
		if !h.authorize(w, r, identity.Observe) {
			return
		}
		writeJSONAgent(w, 200, map[string]any{"schemaVersion": 1, "state": h.m.State()})
	case Ipv6pdPath + "/delegate":
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			problem(w, 405, "method_not_allowed")
			return
		}
		if !h.authorize(w, r, identity.ConfigureNetwork) {
			return
		}
		var body struct {
			Prefix string `json:"prefix"`
			LANLen int    `json:"lanLen"`
		}
		raw, err := readBoundedBody(r, 2<<10)
		if err != nil || json.Unmarshal(raw, &body) != nil {
			problem(w, 400, "invalid_request")
			return
		}
		if body.LANLen == 0 {
			body.LANLen = 64
		}
		pfx, err := netip.ParsePrefix(body.Prefix)
		if err != nil {
			writeJSONAgent(w, 422, map[string]string{"status": "refused", "reason": "prefix is not canonical: " + err.Error()})
			return
		}
		// RA-001: no host-side LAN pre-wiring here — the manager
		// resolves the canonical source itself (installed once by
		// SetLANs) inside ApplyDelegated, for the operator path and
		// the automatic lease lifecycle alike.
		st, err := h.m.ApplyDelegated(pfx, body.LANLen)
		if err != nil {
			writeJSONAgent(w, 422, map[string]any{"status": "refused", "reason": err.Error(), "state": st})
			return
		}
		writeJSONAgent(w, 200, map[string]any{"schemaVersion": 1, "state": st})
	case Ipv6pdPath + "/withdraw":
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			problem(w, 405, "method_not_allowed")
			return
		}
		if !h.authorize(w, r, identity.ConfigureNetwork) {
			return
		}
		st, err := h.m.Withdraw("operator withdrawal")
		if err != nil {
			writeJSONAgent(w, 503, map[string]string{"status": "journal-error", "reason": err.Error()})
			return
		}
		writeJSONAgent(w, 200, map[string]any{"schemaVersion": 1, "state": st})
	default:
		problem(w, 404, "unknown_operation")
	}
}
