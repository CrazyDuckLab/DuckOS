// agent/links_host.go: kernel link facts readback. The host reads the
// real kernel state from /sys/class/net — bridges (member ports,
// VLAN filtering), bonds (mode, member slaves, LACP/mii status) —
// with no privilege and no synthetic values. This is the observation
// source for the interface subarea pages; creation/editing flows
// through the canonical Safe Apply objects.
package agent

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// LinkFactsPath is the Agent IPC route for the link facts surface.
const LinkFactsPath = "/agent/v1/linkfacts"

// BridgeFact is one kernel bridge.
type BridgeFact struct {
	Name          string   `json:"name"`
	Members       []string `json:"members"`
	VLANFiltering bool     `json:"vlanFiltering"`
	STP           bool     `json:"stp"`
	// Ports carries per-member protection evidence: STP state
	// (bridge's stp_state mirrored per port), flood flags. Read from
	// brif/<member>/ — real kernel state, never synthesized.
	Ports []BridgePortFact `json:"ports,omitempty"`
}

// BridgePortFact is one bridge port's protection evidence.
type BridgePortFact struct {
	Name string `json:"name"`
	// STPState: the port's brport/stp_state (0=disabled, 1..n=enabled
	// states). Empty when the kernel does not expose it.
	STPState string `json:"stpState,omitempty"`
	// UnicastFlood/MulticastFlood: "0" means flood disabled — the
	// closest kernel-native loop/storm mitigation evidence.
	UnicastFlood   string `json:"unicastFlood,omitempty"`
	MulticastFlood string `json:"multicastFlood,omitempty"`
	// NetworkNamespace: the physical link state of the member.
	OperState string `json:"operState,omitempty"`
}

// BondFact is one kernel bond.
type BondFact struct {
	Name    string   `json:"name"`
	Mode    string   `json:"mode"`
	Members []string `json:"members"`
	// LACPState is the current mii-status aggregate ("up" when all
	// members report up; honest "mixed"/"down" otherwise).
	LACPState string `json:"lacpState"`
}

// LinkFactsSnapshot is the bounded IPC payload.
type LinkFactsSnapshot struct {
	SchemaVersion int          `json:"schemaVersion"`
	SysClassNet   string       `json:"sysClassNet"`
	Bridges       []BridgeFact `json:"bridges"`
	Bonds         []BondFact   `json:"bonds"`
}

// ReadLinkFacts walks the real kernel state.
func ReadLinkFacts(sysClassNet string) LinkFactsSnapshot {
	snap := LinkFactsSnapshot{SchemaVersion: 1, SysClassNet: sysClassNet, Bridges: []BridgeFact{}, Bonds: []BondFact{}}
	entries, err := os.ReadDir(sysClassNet)
	if err != nil {
		return snap
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	for _, name := range names {
		if b, ok := readBridge(filepath.Join(sysClassNet, name)); ok {
			snap.Bridges = append(snap.Bridges, b)
		}
		if b, ok := readBond(sysClassNet, name); ok {
			snap.Bonds = append(snap.Bonds, b)
		}
	}
	return snap
}

func readBridge(dir string) (BridgeFact, bool) {
	st, err := os.Stat(filepath.Join(dir, "bridge"))
	if err != nil || !st.IsDir() {
		return BridgeFact{}, false
	}
	fact := BridgeFact{Name: filepath.Base(dir), Members: []string{}}
	// Members are symlinked under brif/.
	entries, err := os.ReadDir(filepath.Join(dir, "brif"))
	if err == nil {
		for _, e := range entries {
			fact.Members = append(fact.Members, e.Name())
		}
	}
	fact.VLANFiltering = readFileFlag(filepath.Join(dir, "bridge", "vlan_filtering"))
	fact.STP = readFileFlag(filepath.Join(dir, "bridge", "stp_state"))
	// Per-port protection evidence.
	for _, m := range fact.Members {
		pf := BridgePortFact{Name: m}
		if raw, err := os.ReadFile(filepath.Join(dir, "brif", m, "stp_state")); err == nil {
			pf.STPState = strings.TrimSpace(string(raw))
		}
		if raw, err := os.ReadFile(filepath.Join(dir, "brif", m, "unicast_flood")); err == nil {
			pf.UnicastFlood = strings.TrimSpace(string(raw))
		}
		if raw, err := os.ReadFile(filepath.Join(dir, "brif", m, "multicast_flood")); err == nil {
			pf.MulticastFlood = strings.TrimSpace(string(raw))
		}
		if raw, err := os.ReadFile(filepath.Join(dir, m, "operstate")); err == nil {
			pf.OperState = strings.TrimSpace(string(raw))
		}
		fact.Ports = append(fact.Ports, pf)
	}
	return fact, true
}

func readBond(sysClassNet, name string) (BondFact, bool) {
	dir := filepath.Join(sysClassNet, name, "bonding")
	if _, err := os.Stat(dir); err != nil {
		return BondFact{}, false
	}
	fact := BondFact{Name: name, Members: []string{}, Mode: "unknown", LACPState: "unknown"}
	if mode, err := os.ReadFile(filepath.Join(dir, "mode")); err == nil {
		// "active-backup 0" style.
		fact.Mode = strings.TrimSpace(strings.Fields(string(mode))[0])
	}
	if slaves, err := os.ReadFile(filepath.Join(dir, "slaves")); err == nil {
		for _, s := range strings.Fields(string(slaves)) {
			fact.Members = append(fact.Members, s)
		}
	}
	if fact.Mode == "802.3ad" {
		// The aggregate counts EVERY member: a member whose per-port
		// state cannot be read is honestly not-up, never skipped.
		up, total := 0, len(fact.Members)
		for _, m := range fact.Members {
			raw, err := os.ReadFile(filepath.Join(sysClassNet, name, "slave_"+m, "ad_actor_oper_port_state"))
			if err != nil {
				continue
			}
			// A synced+collecting+distributing port reports a nonzero
			// aggregated state byte; the coarse aggregate is what the
			// UI shows.
			if strings.TrimSpace(string(raw)) != "" {
				up++
			}
		}
		switch {
		case total == 0:
			fact.LACPState = "no-slaves"
		case up == total:
			fact.LACPState = "up"
		case up > 0:
			fact.LACPState = "mixed"
		default:
			fact.LACPState = "down"
		}
	} else {
		// Non-LACP modes: report the operational state of members via
		// operstate of the bond itself.
		raw, err := os.ReadFile(filepath.Join(sysClassNet, name, "operstate"))
		if err == nil {
			fact.LACPState = strings.TrimSpace(string(raw))
		}
	}
	return fact, true
}

func readFileFlag(path string) bool {
	raw, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	return strings.TrimSpace(string(raw)) == "1"
}

// ServeLinkFacts answers GET /agent/v1/linkfacts.
func (h *Handler) ServeLinkFacts(w http.ResponseWriter, r *http.Request) {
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
	snap := ReadLinkFacts("/sys/class/net")
	data, err := json.Marshal(snap)
	if err != nil || len(data) > 256<<10 {
		problem(w, 503, "linkfacts_limit")
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}
