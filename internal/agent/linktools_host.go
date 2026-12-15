// agent/linktools_host.go: bounded kernel FDB/neighbor readback.
// P011/P012 contracts (snooping, MAC limit, discovery) need the
// learned-address tables; this host reads them through `bridge fdb`
// and `ip neigh` with fixed argv through the launcher-free read
// path the agent already uses for link facts. No mutations.
package agent

import (
	"context"
	"encoding/json"
	"net/http"
	"os/exec"
	"strings"
	"time"
)

// LinkToolsPath is the Agent IPC route for the address tables.
const LinkToolsPath = "/agent/v1/linktools"

// LinkToolsTimeout bounds one read.
const LinkToolsTimeout = 5 * time.Second

// FDBEntry is one learned bridge entry.
type FDBEntry struct {
	Iface    string `json:"iface"`
	MAC      string `json:"mac"`
	VLAN     string `json:"vlan,omitempty"`
	Offload  bool   `json:"offload,omitempty"`
	External bool   `json:"external,omitempty"`
}

// NeighEntry is one IP neighbor.
type NeighEntry struct {
	Iface  string `json:"iface"`
	IP     string `json:"ip"`
	MAC    string `json:"mac,omitempty"`
	State  string `json:"state,omitempty"`
	Router bool   `json:"router,omitempty"`
}

// LinkToolsSnapshot is the bounded payload.
type LinkToolsSnapshot struct {
	SchemaVersion int          `json:"schemaVersion"`
	FDB           []FDBEntry   `json:"fdb"`
	Neighbors     []NeighEntry `json:"neighbors"`
	Reason        string       `json:"reason,omitempty"`
}

var linkToolsExec = func(ctx context.Context, name string, args ...string) ([]byte, error) {
	ctx2, cancel := context.WithTimeout(ctx, LinkToolsTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx2, name, args...)
	cmd.Env = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "LANG=C", "LC_ALL=C"}
	return cmd.Output()
}

// ReadLinkTools runs `bridge -j fdb show` and `ip -j neigh show`.
func ReadLinkTools(ctx context.Context) LinkToolsSnapshot {
	snap := LinkToolsSnapshot{SchemaVersion: 1, FDB: []FDBEntry{}, Neighbors: []NeighEntry{}}
	fdbOut, err := linkToolsExec(ctx, "bridge", "-j", "fdb", "show")
	if err != nil {
		snap.Reason = "bridge fdb is unavailable"
		return snap
	}
	if len(fdbOut) > 256<<10 {
		snap.Reason = "fdb output exceeds bound"
		return snap
	}
	var rawFDB []struct {
		IfaceName string `json:"ifname"`
		MAC       string `json:"mac"`
		VLAN      int    `json:"vlan,omitempty"`
		Offload   bool   `json:"offload"`
		External  bool   `json:"extern_learn"`
	}
	if json.Unmarshal(fdbOut, &rawFDB) == nil {
		for _, e := range rawFDB {
			if e.MAC == "" || strings.Count(e.MAC, ":") != 5 {
				continue
			}
			snap.FDB = append(snap.FDB, FDBEntry{
				Iface: e.IfaceName, MAC: e.MAC,
				VLAN: func() string {
					if e.VLAN > 0 {
						return itoaStrings(e.VLAN)
					}
					return ""
				}(),
				Offload: e.Offload, External: e.External,
			})
		}
	}

	neighOut, err := linkToolsExec(ctx, "ip", "-j", "neigh", "show")
	if err != nil {
		snap.Reason = "ip neigh is unavailable"
		return snap
	}
	if len(neighOut) > 256<<10 {
		snap.Reason = "neighbor output exceeds bound"
		return snap
	}
	var rawNeigh []struct {
		IfaceName string `json:"ifname"`
		Dst       string `json:"dst"`
		LLAddr    string `json:"lladdr,omitempty"`
		State     string `json:"state,omitempty"`
		Router    bool   `json:"router,omitempty"`
	}
	if json.Unmarshal(neighOut, &rawNeigh) == nil {
		for _, n := range rawNeigh {
			if n.Dst == "" {
				continue
			}
			snap.Neighbors = append(snap.Neighbors, NeighEntry{
				Iface: n.IfaceName, IP: n.Dst, MAC: n.LLAddr,
				State: n.State, Router: n.Router,
			})
		}
	}
	return snap
}

func itoaStrings(n int) string {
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

// ServeLinkTools answers GET /agent/v1/linktools.
func (h *Handler) ServeLinkTools(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		problem(w, 405, "method_not_allowed")
		return
	}
	if r.URL.RawQuery != "" || r.ContentLength != 0 {
		problem(w, 400, "invalid_request")
		return
	}
	snap := ReadLinkTools(r.Context())
	data, err := json.Marshal(snap)
	if err != nil || len(data) > 512<<10 {
		problem(w, 503, "linktools_limit")
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}
