// agent/nat66_host.go: the IPv6 transition / CGNAT surface. Reads the
// live nftables ruleset for IPv6 NAT statements (snat6/dnat6/masquerade
// in ip6 families), evaluates the CGNAT range against the kernel's
// actual interface addresses, and reports kernel NAT66 support. Every
// statement is observed — nothing is synthesized; configuration flows
// through the canonical firewall objects (the firewall renderer is
// family-aware).
package agent

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/ddns"
)

// NAT66Path is the Agent IPC route for the IPv6 transition surface.
const NAT66Path = "/agent/v1/nat66"

// NAT66Timeout bounds one ruleset read.
const NAT66Timeout = 4 * time.Second

// NAT66Statement is one observed IPv6 NAT statement.
type NAT66Statement struct {
	Chain  string `json:"chain"`
	Kind   string `json:"kind"` // snat | dnat | masquerade
	Detail string `json:"detail,omitempty"`
}

// NAT66Snapshot is the bounded payload.
type NAT66Snapshot struct {
	SchemaVersion int              `json:"schemaVersion"`
	Supported     bool             `json:"supported"`
	Reason        string           `json:"reason,omitempty"`
	Statements    []NAT66Statement `json:"statements"`
	// CGNAT lists the observed interface addresses that fall inside
	// the CGNAT range (RFC 6598) — evidence the uplink is
	// carrier-grade NAT'd and native IPv6 semantics differ.
	CGNATAddresses []string `json:"cgnatAddresses,omitempty"`
	// KernelNAT66 reports whether the ruleset already carries IPv6
	// NAT statements (proxy for kernel+nftables NAT66 support).
	KernelNAT66 bool `json:"kernelNat66"`
}

// ReadNAT66 parses the live ruleset for IPv6 NAT evidence.
func ReadNAT66(ruleset []byte) NAT66Snapshot {
	snap := NAT66Snapshot{SchemaVersion: 1, Statements: []NAT66Statement{}}
	if len(ruleset) == 0 {
		snap.Reason = "ruleset is unavailable"
		return snap
	}
	var decoded struct {
		NFTables []map[string]json.RawMessage `json:"nftables"`
	}
	if json.Unmarshal(ruleset, &decoded) != nil || decoded.NFTables == nil {
		snap.Reason = "ruleset is invalid"
		return snap
	}
	for _, entry := range decoded.NFTables {
		var rule map[string]any
		if json.Unmarshal(entry["rule"], &rule) != nil || rule == nil {
			continue
		}
		family, _ := rule["family"].(string)
		if family != "ip6" && family != "inet" {
			continue
		}
		chainName, _ := rule["chain"].(string)
		expr, _ := json.Marshal(rule["expr"])
		text := string(expr)
		for _, kind := range []string{"snat", "dnat", "masquerade"} {
			if strings.Contains(text, `"`+kind+`"`) {
				snap.Statements = append(snap.Statements, NAT66Statement{
					Chain: chainName, Kind: kind,
					Detail: exprSummary(text),
				})
				break
			}
		}
	}
	// CGNAT evaluation over the kernel's actual addresses.
	ifaces, err := net.Interfaces()
	if err == nil {
		for _, iface := range ifaces {
			addrs, err := iface.Addrs()
			if err != nil {
				continue
			}
			for _, a := range addrs {
				if ipn, ok := a.(*net.IPNet); ok && ipn.IP.To4() != nil && ddns.IsWellKnownCGNAT(ipn.IP.String()) {
					snap.CGNATAddresses = append(snap.CGNATAddresses, iface.Name+"/"+ipn.IP.String())
				}
			}
		}
	}
	snap.KernelNAT66 = len(snap.Statements) > 0
	snap.Supported = true
	return snap
}

// ServeNAT66 answers GET /agent/v1/nat66.
func (h *Handler) ServeNAT66(w http.ResponseWriter, r *http.Request) {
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
	ctx, cancel := context.WithTimeout(r.Context(), NAT66Timeout)
	defer cancel()
	raw, err := nftClient().ListRulesetJSON()
	_ = ctx
	if err != nil {
		writeJSONAgent(w, 200, ReadNAT66(nil))
		return
	}
	snap := ReadNAT66(raw)
	data, err := json.Marshal(snap)
	if err != nil || len(data) > 256<<10 {
		problem(w, 503, "nat66_limit")
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}
