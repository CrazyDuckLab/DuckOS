// agent/explain_host.go: the "explain why / what-if" bridge. The
// explain package owns the full path-chain model; this host implements
// its Engine interface over the REAL runtime sources the agent
// already has — kernel link facts for interfaces, the nftables
// ruleset through the privileged launcher for firewall and NAT
// decisions, the routing table for routes, dnsmasq configuration for
// local DNS, and the multiwan health for WAN verdicts. Every hop in
// the produced chain is labeled observed or configured; nothing is
// synthesized.
package agent

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/explain"
)

// ExplainPath is the Agent IPC route for the explain surface.
const ExplainPath = "/agent/v1/explain"

// ExplainTimeout bounds one chain build.
const ExplainTimeout = 4 * time.Second

// ExplainHost answers path questions.
type ExplainHost struct {
	mu       sync.Mutex
	builder  *explain.Builder
	links    func() LinkFactsSnapshot
	ruleset  func(ctx context.Context) ([]byte, error)
	routes   func(ctx context.Context) ([]byte, error)
	dnsHost  *LinuxObjectsHost
	healthFn func() map[string]string
}

// NewExplainHost wires the bridge. Any nil source degrades that
// aspect honestly (missing evidence), never fabricates.
func NewExplainHost(
	links func() LinkFactsSnapshot,
	ruleset func(ctx context.Context) ([]byte, error),
	routes func(ctx context.Context) ([]byte, error),
	dnsHost *LinuxObjectsHost,
	healthFn func() map[string]string,
) *ExplainHost {
	h := &ExplainHost{links: links, ruleset: ruleset, routes: routes, dnsHost: dnsHost, healthFn: healthFn}
	h.builder = explain.NewBuilder(h, explainNow)
	return h
}

// explainNow keeps the builder clock injectable for tests.
var explainNow = func() time.Time { return time.Now().UTC() }

// contextWithTimeout mirrors the shared helper without importing the
// whole context wiring here.
func contextWithTimeout(d time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), d)
}

// Build runs the chain.
func (h *ExplainHost) Build(src, dst explain.Endpoint) (explain.Chain, error) {
	return h.builder.Build(src, dst)
}

// --- explain.Engine implementation over real sources ---

// Topology projects the real kernel interfaces with their actual
// addresses, classified by the link facts (bridge/bond/port/slave).
func (h *ExplainHost) Topology() explain.TopologySnapshot {
	snap := explain.TopologySnapshot{Interfaces: []explain.InterfaceInfo{}, VLANS: []explain.VLANInfo{}, WANs: []explain.WANInfo{}, Devices: []explain.DeviceInfo{}}
	kind := map[string]bool{}
	loopbackSeen := false
	if h.links != nil {
		lf := h.links()
		for _, b := range lf.Bridges {
			kind[b.Name] = true
			for _, m := range b.Members {
				kind[m] = true
			}
		}
		for _, b := range lf.Bonds {
			kind[b.Name] = true
			for _, m := range b.Members {
				kind[m] = true
			}
		}
	}
	ifaces, err := net.Interfaces()
	if err != nil {
		return snap
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagLoopback != 0 {
			loopbackSeen = true
		}
		info := explain.InterfaceInfo{Name: iface.Name, Kind: "ethernet", Up: iface.Flags&net.FlagUp != 0}
		if kind[iface.Name] {
			info.Kind = "fabric"
		}
		addrs, err := iface.Addrs()
		if err == nil {
			for _, a := range addrs {
				if ipn, ok := a.(*net.IPNet); ok && ipn.IP.To4() != nil && info.Address == "" {
					info.Address = ipn.IP.String()
				}
			}
		}
		snap.Interfaces = append(snap.Interfaces, info)
	}
	_ = loopbackSeen
	return snap
}

// Routes reads the main routing table.
func (h *ExplainHost) Routes(src explain.Endpoint) []explain.RouteInfo {
	out := []explain.RouteInfo{}
	if h.routes == nil {
		return out
	}
	ctx, cancel := contextWithTimeout(ExplainTimeout)
	defer cancel()
	raw, err := h.routes(ctx)
	if err != nil {
		return out
	}
	for _, line := range strings.Split(string(raw), "\n") {
		f := strings.Fields(line)
		if len(f) < 3 {
			continue
		}
		r := explain.RouteInfo{Observed: true}
		switch f[0] {
		case "default":
			r.Destination = "default"
		default:
			if _, _, err := net.ParseCIDR(f[0]); err != nil {
				continue
			}
			r.Destination = f[0]
		}
		for i := 1; i < len(f)-1; i++ {
			switch f[i] {
			case "via":
				r.Gateway = f[i+1]
			case "dev":
				r.Interface = f[i+1]
			}
		}
		if r.Interface == "" {
			continue
		}
		out = append(out, r)
	}
	return out
}

// Firewall scans the live nftables ruleset for accept/drop/reject
// verdict statements visible to the launcher.
func (h *ExplainHost) Firewall(src, dst explain.Endpoint) []explain.RuleInfo {
	out := []explain.RuleInfo{}
	rctx, rcancel := contextWithTimeout(ExplainTimeout)
	defer rcancel()
	raw, err := h.ruleset(rctx)
	if err != nil {
		return out
	}
	var decoded struct {
		NFTables []map[string]json.RawMessage `json:"nftables"`
	}
	if json.Unmarshal(raw, &decoded) != nil {
		return out
	}
	pos := 0
	for _, entry := range decoded.NFTables {
		var rule map[string]any
		if json.Unmarshal(entry["rule"], &rule) != nil || rule == nil {
			continue
		}
		chainName := ""
		if c, ok := rule["chain"].(string); ok {
			chainName = c
		} else if _, isChain := entry["chain"]; isChain {
			// chain objects carry the name; rules reference by handle
			// in the raw dump, the family/chain fields are flattened
			// by the launcher response when present.
			chainName = "nftables"
		}
		exprJSON, _ := json.Marshal(rule["expr"])
		expr := string(exprJSON)
		pos++
		action := ""
		for _, verdict := range []string{"accept", "drop", "reject"} {
			if strings.Contains(expr, `"`+verdict+`"`) {
				action = verdict
				break
			}
		}
		if action == "" {
			continue
		}
		out = append(out, explain.RuleInfo{
			Chain: chainName, Action: action,
			Match: exprSummary(expr), Observed: true, Position: pos,
		})
	}
	return out
}

// exprSummary renders a bounded statement summary.
func exprSummary(expr string) string {
	expr = strings.TrimSpace(expr)
	if len(expr) > 120 {
		expr = expr[:120]
	}
	return expr
}

// NAT scans the ruleset for dnat/snat/masquerade statements.
func (h *ExplainHost) NAT(src, dst explain.Endpoint) []explain.NATInfo {
	out := []explain.NATInfo{}
	nctx, ncancel := contextWithTimeout(ExplainTimeout)
	defer ncancel()
	raw, err := h.ruleset(nctx)
	if err != nil {
		return out
	}
	var decoded struct {
		NFTables []map[string]json.RawMessage `json:"nftables"`
	}
	if json.Unmarshal(raw, &decoded) != nil {
		return out
	}
	for _, entry := range decoded.NFTables {
		var rule map[string]any
		if json.Unmarshal(entry["rule"], &rule) != nil || rule == nil {
			continue
		}
		expr, _ := json.Marshal(rule["expr"])
		for _, kind := range []string{"dnat", "snat", "masquerade"} {
			if strings.Contains(string(expr), `"`+kind+`"`) {
				out = append(out, explain.NATInfo{Kind: kind, Source: "nftables", Dest: exprSummary(string(expr))})
				break
			}
		}
	}
	return out
}

// TunnelsFor reports nothing in V1 — wireguard observation is wired
// through its own surface and not yet correlated per source here.
func (h *ExplainHost) TunnelsFor(explain.Endpoint) []explain.TunnelInfo {
	return []explain.TunnelInfo{}
}

// DNS resolves local names from the dnsmasq address= records.
func (h *ExplainHost) DNS(name string) (string, bool) {
	if h.dnsHost == nil {
		return "", false
	}
	items, err := h.dnsHost.dnsmasqObjects("dns.zone", "address=/")
	if err != nil {
		return "", false
	}
	for _, it := range items {
		observed, _ := it.Observed.(map[string]any)
		line, _ := observed["line"].(string)
		// address=/name/ip
		parts := strings.Split(strings.TrimPrefix(line, "address=/"), "/")
		if len(parts) == 2 && strings.TrimRight(parts[0], ".") == strings.TrimRight(name, ".") {
			return parts[1], true
		}
	}
	return "", false
}

// WANs projects multiwan member health.
func (h *ExplainHost) WANs() []explain.WANInfo {
	out := []explain.WANInfo{}
	if h.healthFn == nil {
		return out
	}
	for id, state := range h.healthFn() {
		out = append(out, explain.WANInfo{ID: id, Healthy: state == "up", Link: id})
	}
	return out
}

// --- IPC ---

// ServeExplain answers GET /agent/v1/explain?src=<addr>&dst=<addr|name>.
func (h *ExplainHost) ServeExplain(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		problem(w, 405, "method_not_allowed")
		return
	}
	if r.ContentLength != 0 {
		problem(w, 400, "invalid_request")
		return
	}
	q := r.URL.Query()
	srcAddr, dstAddr := strings.TrimSpace(q.Get("src")), strings.TrimSpace(q.Get("dst"))
	if srcAddr == "" || dstAddr == "" || net.ParseIP(srcAddr) == nil {
		problem(w, 422, "explain_invalid_endpoints")
		return
	}
	if _, err := os.Stat("/proc/net/route"); err != nil {
		problem(w, 503, "explain_unavailable")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), ExplainTimeout)
	defer cancel()
	_ = ctx
	chain, err := h.Build(explain.Endpoint{Address: srcAddr}, explain.Endpoint{Address: dstAddr})
	if err != nil {
		writeJSONAgent(w, 422, map[string]string{"status": "refused", "reason": err.Error()})
		return
	}
	data, err := json.Marshal(chain)
	if err != nil || len(data) > 256<<10 {
		problem(w, 503, "explain_limit")
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// NftRulesetJSON fetches the live ruleset through the privileged
// launcher IPC (exported for the composition root).
func NftRulesetJSON(ctx context.Context) ([]byte, error) {
	return nftClient().ListRulesetJSON()
}

// MainRouteTable reads the main routing table from the kernel.
func MainRouteTable(ctx context.Context) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "ip", "route", "show", "table", "main")
	cmd.Env = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "LANG=C", "LC_ALL=C"}
	return cmd.Output()
}
