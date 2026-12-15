package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/object"
)

const LinuxObjectsPathPrefix = "/agent/v1/objects/linux/"

const linuxObjectsMaxBytes = 128 << 10

var linuxObjectKinds = map[string]bool{
	"network.firewall.rule": true,
	"network.firewall.set":  true,
	"network.lease":         true,
	"dns.zone":              true,
	"dhcp.subnet":           true,
	"bgp.peer":              true,
	"ospf.area":             true,
	"isis.area":             true,
	"route.map":             true,
	"routing.vrf":           true,
	"routing.bfd":           true,
	"routing.rpki":          true,
	"routing.pim":           true,
	"routing.vrrp":          true,
}

type linuxObjectRunner interface {
	Run(ctx context.Context, name string, args ...string) ([]byte, error)
	ReadFile(path string) ([]byte, error)
	Glob(pattern string) ([]string, error)
}

type osLinuxObjectRunner struct{}

func (osLinuxObjectRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	return cmd.Output()
}
func (osLinuxObjectRunner) ReadFile(path string) ([]byte, error)  { return os.ReadFile(path) }
func (osLinuxObjectRunner) Glob(pattern string) ([]string, error) { return filepath.Glob(pattern) }

// launcherObjectsRunner is the production runner: identical to the
// os runner except that the nftables ruleset listing is served by
// the privileged duck-nft-launcher over IPC instead of a direct nft
// exec, which the zero-capability agent cannot perform.
type launcherObjectsRunner struct{ osLinuxObjectRunner }

func (launcherObjectsRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	if name == "nft" && len(args) == 3 && args[0] == "-j" && args[1] == "list" && args[2] == "ruleset" {
		return nftClient().ListRulesetJSON()
	}
	return osLinuxObjectRunner{}.Run(ctx, name, args...)
}

func NewProductionLinuxObjectsHost() *LinuxObjectsHost {
	return &LinuxObjectsHost{runner: launcherObjectsRunner{}}
}

// NewProductionLinuxObjectsHostWithPathspace is the managed-install
// constructor: the FRR observer's vtysh MUST carry the pathspace flag
// (`-N <pathspace>`), otherwise vtysh attaches to the default pathspace
// where no DuckOS daemons run and every FRR-backed object observation
// (route.map, bgp.peer, ospf.area, ...) fails with "failed to connect
// to any daemons" (independent witness: outputs/codex-handoff-f94ed28
// — the P034 page showed 0 rows on a stand whose running config HAD
// the committed route-map).
func NewProductionLinuxObjectsHostWithPathspace(pathspace string) *LinuxObjectsHost {
	return &LinuxObjectsHost{runner: pathspaceObjectsRunner{pathspace: pathspace}}
}

// pathspaceObjectsRunner wraps the launcher runner and injects the
// FRR pathspace flag into vtysh invocations.
type pathspaceObjectsRunner struct {
	launcherObjectsRunner
	pathspace string
}

func (r pathspaceObjectsRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	if name == "vtysh" && len(args) >= 2 && args[0] == "-c" {
		return r.launcherObjectsRunner.Run(ctx, name, append([]string{"-N", r.pathspace}, args...)...)
	}
	return r.launcherObjectsRunner.Run(ctx, name, args...)
}

type LinuxObjectsHost struct {
	runner linuxObjectRunner
}

func NewLinuxObjectsHost(r linuxObjectRunner) *LinuxObjectsHost {
	if r == nil {
		r = launcherObjectsRunner{}
	}
	return &LinuxObjectsHost{runner: r}
}

func (h *LinuxObjectsHost) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h == nil || h.runner == nil {
		writeLinuxObjectsProblem(w, 503, "engine_unavailable", "Linux object source is not configured.")
		return
	}
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		writeLinuxObjectsProblem(w, 405, "method_not_allowed", "Linux object source accepts GET only.")
		return
	}
	if r.URL.RawQuery != "" || r.URL.ForceQuery || r.ContentLength != 0 || len(r.TransferEncoding) != 0 {
		writeLinuxObjectsProblem(w, 400, "invalid_request", "Linux object request must not include body or query.")
		return
	}
	kind := strings.TrimPrefix(r.URL.EscapedPath(), LinuxObjectsPathPrefix)
	if !linuxObjectKinds[kind] {
		writeLinuxObjectsProblem(w, 404, "not_found", "Unknown Linux object kind.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2500*time.Millisecond)
	defer cancel()
	items, err := h.list(ctx, kind)
	if err != nil {
		writeLinuxObjectsProblem(w, 503, "engine_unavailable", err.Error())
		return
	}
	total := len(items)
	col := object.Collection{
		SnapshotID: "agent-linux-" + kind + "-" + shortHashObjects(items),
		Total:      &total,
		Complete:   true,
		Items:      items,
	}
	writeLinuxObjectsJSON(w, 200, col)
}

func (h *LinuxObjectsHost) list(ctx context.Context, kind string) ([]object.ViewObject, error) {
	switch kind {
	case "network.firewall.rule":
		return h.nftObjects(ctx, kind, "rule")
	case "network.firewall.set":
		return h.nftObjects(ctx, kind, "set")
	case "network.lease":
		return h.leaseObjects()
	case "dns.zone":
		// host-record= carries the managed A/AAAA records (Render writes
		// one per Record); without it the scopes page listed zero
		// committed records (live witness: the independent observation
		// test fed the real Render output and got an empty list).
		return h.dnsmasqObjects(kind, "host-record=", "server=", "address=", "local=")
	case "dhcp.subnet":
		return h.dhcpSubnetObjects()
	case "bgp.peer", "ospf.area", "isis.area", "route.map",
		"routing.vrf", "routing.bfd", "routing.rpki", "routing.pim", "routing.vrrp":
		return h.frrObjects(ctx, kind)
	default:
		return nil, errors.New("unsupported Linux object kind")
	}
}

func (h *LinuxObjectsHost) nftObjects(ctx context.Context, kind, needle string) ([]object.ViewObject, error) {
	// The production runner (launcherObjectsRunner) serves this read
	// through the privileged duck-nft-launcher: the zero-capability
	// agent cannot exec nft directly (BETA.3 remediation). Tests
	// inject fake runners at the same seam.
	data, err := h.runner.Run(ctx, "nft", "-j", "list", "ruleset")
	if err != nil {
		return nil, errors.New("nftables runtime is unavailable")
	}
	if len(data) > linuxObjectsMaxBytes {
		return nil, errors.New("nftables observation exceeds size limit")
	}
	var decoded struct {
		NFTables []map[string]json.RawMessage `json:"nftables"`
	}
	if err := json.Unmarshal(data, &decoded); err != nil || decoded.NFTables == nil {
		return nil, errors.New("nftables observation is invalid")
	}
	rows := make([]object.ViewObject, 0)
	for _, entry := range decoded.NFTables {
		raw, ok := entry[needle]
		if !ok {
			continue
		}
		var observed map[string]any
		if err := json.Unmarshal(raw, &observed); err != nil || observed == nil {
			return nil, errors.New("nftables object is invalid")
		}
		rows = append(rows, linuxObservedObject(kind, kind+"-"+shortHashAny(observed), observed))
	}
	return rows, nil
}

func collectNFTObjects(kind string, v any, needle string) []object.ViewObject {
	var out []object.ViewObject
	var walk func(any)
	walk = func(x any) {
		switch t := x.(type) {
		case []any:
			for _, v := range t {
				walk(v)
			}
		case map[string]any:
			if raw, ok := t[needle]; ok {
				out = append(out, linuxObservedObject(kind, kind+"-"+shortHashAny(raw), raw))
			}
			for _, v := range t {
				walk(v)
			}
		}
	}
	walk(v)
	return out
}

func (h *LinuxObjectsHost) leaseObjects() ([]object.ViewObject, error) {
	// The managed dnsmasq lease file FIRST: the Safe Apply render
	// points dhcp-leasefile at /var/lib/duckos-dnsmasq/leases, so the
	// generic network.lease source read only legacy Debian paths and
	// reported "DHCP lease source is unavailable" on a managed install
	// (live witness: the independent observation test with the managed
	// lease file returned nothing). The legacy paths stay as fallbacks
	// for hosts where the product does not own the DNS service.
	paths := []string{"/var/lib/duckos-dnsmasq/leases", "/var/lib/misc/dnsmasq.leases", "/var/lib/dnsmasq/dnsmasq.leases", "/var/lib/NetworkManager/dnsmasq.leases"}
	var found bool
	var out []object.ViewObject
	for _, p := range paths {
		data, err := h.runner.ReadFile(p)
		if err != nil {
			continue
		}
		found = true
		for _, line := range strings.Split(string(data), "\n") {
			fields := strings.Fields(line)
			if len(fields) < 3 {
				continue
			}
			id := fields[2] + "-" + fields[1]
			out = append(out, linuxObservedObject("network.lease", id, map[string]any{
				"expires": fields[0],
				"mac":     fields[1],
				"address": fields[2],
				"name":    fieldOr(fields, 3),
				"source":  p,
			}))
		}
	}
	if !found {
		return nil, errors.New("DHCP lease source is unavailable")
	}
	return out, nil
}

func (h *LinuxObjectsHost) dnsmasqObjects(kind string, prefixes ...string) ([]object.ViewObject, error) {
	lines, err := h.dnsmasqLines(prefixes...)
	if err != nil {
		return nil, err
	}
	out := make([]object.ViewObject, 0, len(lines))
	for _, l := range lines {
		out = append(out, linuxObservedObject(kind, shortHash(l.line), map[string]any{"line": scrubConfigLine(l.line), "source": l.source}))
	}
	return out, nil
}

// dnsmasqLine is one non-comment config line that matched a prefix.
type dnsmasqLine struct {
	line   string
	source string
}

// dnsmasqLines reads the configuration the service actually consumes:
// the managed artifact /etc/duckos-dnsmasq/dnsmasq.conf (the Safe Apply
// swaps write it; the unit's ExecStart points at it). The legacy
// /etc/dnsmasq.d scan stays as a fallback. Reading only /etc/dnsmasq.d
// made every committed scope invisible on the scopes page — the page
// showed "0 of 0" while the managed artifact carried the serving
// dhcp-range lines (live witness on duck-lab-a).
func (h *LinuxObjectsHost) dnsmasqLines(prefixes ...string) ([]dnsmasqLine, error) {
	files := []string{"/etc/duckos-dnsmasq/dnsmasq.conf"}
	legacy, _ := h.runner.Glob("/etc/dnsmasq.d/*.conf")
	files = append(files, legacy...)
	files = append(files, "/etc/dnsmasq.conf")
	var found bool
	var out []dnsmasqLine
	for _, p := range files {
		data, err := h.runner.ReadFile(p)
		if err != nil {
			continue
		}
		found = true
		for _, line := range strings.Split(string(data), "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			for _, pref := range prefixes {
				if strings.HasPrefix(line, pref) {
					out = append(out, dnsmasqLine{line: line, source: p})
					break
				}
			}
		}
	}
	if !found {
		return nil, errors.New("DNS/DHCP configuration source is unavailable")
	}
	return out, nil
}

// dhcpSubnetObjects renders the managed dhcp-range lines as
// intent-addressable rows. The row id IS the subnet selector the
// dhcp.subnet delete path consumes (api/config_intent.go: the delete's
// object id is the subnet), and the desired carries the parsed range so
// the edit dialog prefills from the serving state. Hash-id rows with
// no desired made the row-level delete impossible (the compose resolved
// nothing by the line hash) and the edit seed empty (live witness on
// duck-lab-a: the scopes page listed the committed scope with
// observe-only permissions and no usable row identity).
func (h *LinuxObjectsHost) dhcpSubnetObjects() ([]object.ViewObject, error) {
	lines, err := h.dnsmasqLines("dhcp-range=")
	if err != nil {
		return nil, err
	}
	out := make([]object.ViewObject, 0, len(lines))
	for _, l := range lines {
		subnet, desired, ok := parseDhcpRange(l.line)
		if !ok {
			continue
		}
		out = append(out, object.ViewObject{
			Ref:              object.ObjectRef{Kind: "dhcp.subnet", ID: subnet},
			DisplayName:      subnet,
			Desired:          desired,
			Observed:         map[string]any{"line": scrubConfigLine(l.line), "source": l.source},
			Availability:     object.Available,
			SupportedActions: object.SupportedActions{"observe", "configure"},
			Permissions:      object.PermissionSet{Observe: true, Configure: true, Delete: true},
		})
	}
	return out, nil
}

// parseDhcpRange extracts the intent identity from a dnsmasq dhcp-range
// line. The managed render is
//
//	dhcp-range=set:<iface>,<start>,<end>,<netmask>,<lease>s
//
// legacy tag/untagged shapes degrade to a /24 when the mask is absent.
// The returned id is the masked subnet prefix — the exact selector the
// dhcp.subnet compose consumes.
func parseDhcpRange(line string) (string, map[string]any, bool) {
	rest := strings.TrimPrefix(line, "dhcp-range=")
	fields := strings.Split(rest, ",")
	// Drop the set:<tag> / tag:<tag> selector field.
	if len(fields) > 0 && (strings.HasPrefix(fields[0], "set:") || strings.HasPrefix(fields[0], "tag:")) {
		fields = fields[1:]
	}
	if len(fields) < 2 {
		return "", nil, false
	}
	start, err := netip.ParseAddr(fields[0])
	if err != nil || !start.IsValid() || !start.Is4() {
		return "", nil, false
	}
	end, err := netip.ParseAddr(fields[1])
	if err != nil || !end.IsValid() {
		return "", nil, false
	}
	bits := 24
	if len(fields) >= 3 {
		mask, mErr := netip.ParseAddr(fields[2])
		if mErr == nil && mask.IsValid() && mask.Is4() {
			bits = 0
			for _, by := range mask.As4() {
				for i := 7; i >= 0; i-- {
					if by&(1<<uint(i)) != 0 {
						bits++
					}
				}
			}
		}
	}
	subnet := netip.PrefixFrom(start, bits).Masked()
	lease := 3600
	if len(fields) >= 4 {
		if n, lErr := strconv.Atoi(strings.TrimSuffix(fields[3], "s")); lErr == nil && n > 0 {
			lease = n
		}
	}
	desired := map[string]any{
		"subnet":       subnet.String(),
		"rangeStart":   fields[0],
		"rangeEnd":     fields[1],
		"leaseSeconds": lease,
	}
	return subnet.String(), desired, true
}

func (h *LinuxObjectsHost) frrObjects(ctx context.Context, kind string) ([]object.ViewObject, error) {
	if kind == "routing.vrrp" {
		return h.keepalivedObjects(kind)
	}
	data, err := h.runner.Run(ctx, "vtysh", "-c", "show running-config")
	if err != nil {
		return nil, errors.New("FRR runtime observation is unavailable")
	}
	if len(data) > linuxObjectsMaxBytes {
		return nil, errors.New("FRR runtime observation exceeds size limit")
	}
	lines := relevantFRRLines(kind, string(data))
	out := make([]object.ViewObject, 0, len(lines))
	for _, line := range lines {
		out = append(out, frrConfigurableObject(kind, shortHash(line), map[string]any{"line": scrubConfigLine(line), "source": "frr"}))
	}
	return out, nil
}

// keepalivedObjects reads the keepalived configuration (VRRP) from
// its well-known path. keepalived is not FRR; this is the honest
// observation source for VRRP evidence.
func (h *LinuxObjectsHost) keepalivedObjects(kind string) ([]object.ViewObject, error) {
	data, err := h.runner.ReadFile("/etc/keepalived/keepalived.conf")
	if err != nil {
		return nil, errors.New("keepalived configuration is unavailable")
	}
	var inVRRP bool
	out := []object.ViewObject{}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "vrrp_instance ") {
			inVRRP = true
			out = append(out, linuxObservedObject(kind, shortHash(line), map[string]any{"line": line, "source": "keepalived"}))
			continue
		}
		if inVRRP {
			if line == "}" {
				inVRRP = false
				continue
			}
			if line != "" && !strings.HasPrefix(line, "!") {
				out = append(out, linuxObservedObject(kind, shortHash(line), map[string]any{"line": scrubConfigLine(line), "source": "keepalived"}))
			}
		}
	}
	return out, nil
}

func relevantFRRLines(kind, data string) []string {
	var out []string
	for _, line := range strings.Split(data, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case kind == "bgp.peer" && (strings.HasPrefix(line, "neighbor ") || strings.HasPrefix(line, "router bgp ")):
			out = append(out, line)
		case kind == "ospf.area" && strings.Contains(line, " area "):
			out = append(out, line)
		case kind == "isis.area" && (strings.HasPrefix(line, "router isis") || strings.HasPrefix(line, "net ")):
			out = append(out, line)
		case kind == "route.map" && strings.HasPrefix(line, "route-map "):
			out = append(out, line)
		case kind == "routing.vrf" && (strings.HasPrefix(line, "vrf ") || strings.HasPrefix(line, "address-family ")):
			out = append(out, line)
		case kind == "routing.bfd" && (strings.HasPrefix(line, "bfd") || strings.Contains(line, "detect-multiplier") || strings.HasPrefix(line, " peer ")):
			out = append(out, line)
		case kind == "routing.rpki" && (strings.HasPrefix(line, "rpki") || strings.HasPrefix(line, "rtr ")):
			out = append(out, line)
		case kind == "routing.pim" && (strings.HasPrefix(line, "pim") || strings.Contains(line, "pim sm") || strings.HasPrefix(line, "rp address")):
			out = append(out, line)
		case kind == "routing.vrrp":
			// keepalived is not FRR; VRRP observation comes from the
			// keepalived config if present, not vtysh.
			out = append(out, line)
		}
	}
	return out
}

func linuxObservedObject(kind, id string, observed any) object.ViewObject {
	return object.ViewObject{
		Ref:              object.ObjectRef{Kind: kind, ID: id},
		DisplayName:      id,
		Observed:         observed,
		Availability:     object.Available,
		SupportedActions: object.SupportedActions{"observe"},
		Permissions:      object.PermissionSet{Observe: true},
	}
}

// frrConfigurableObject is an observed FRR stanza the dashboard can
// edit THROUGH THE FRR TRANSACTION CHANNEL (the bgp.peer and route.map
// bindings merge the operator's change into the stored config and
// apply it server-side). The rows therefore advertise configure (and
// delete) so the objects page renders the Create/Edit affordances the
// binding actually serves — observe-only rows hid the toolbar Create
// once the pathspace fix made the observation work (live witness:
// outputs/codex-handoff-f94ed28 final campaign, P034 with a committed
// stanza). The read itself stays observe-scoped: the observed payload
// never carries secrets (the status scrub runs before the lister).
func frrConfigurableObject(kind, id string, observed any) object.ViewObject {
	v := linuxObservedObject(kind, id, observed)
	v.SupportedActions = object.SupportedActions{"observe", "edit", "delete"}
	v.Permissions = object.PermissionSet{Observe: true, Configure: true, Delete: true}
	return v
}

func writeLinuxObjectsJSON(w http.ResponseWriter, status int, payload any) {
	data, err := json.Marshal(payload)
	if err != nil {
		writeLinuxObjectsProblem(w, 503, "encode_failed", "Linux object response could not be encoded.")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(data)
}

func writeLinuxObjectsProblem(w http.ResponseWriter, status int, code, message string) {
	writeLinuxObjectsJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}

func scrubConfigLine(s string) string {
	lower := strings.ToLower(s)
	for _, word := range []string{"password", "secret", "key", "token"} {
		if strings.Contains(lower, word) {
			return "[redacted]"
		}
	}
	return s
}

func shortHashObjects(v []object.ViewObject) string { return shortHashAny(v) }
func shortHashAny(v any) string {
	data, _ := json.Marshal(v)
	return shortHash(string(data))
}
func shortHash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])[:16]
}
func fieldOr(fields []string, i int) string {
	if i >= 0 && i < len(fields) {
		return fields[i]
	}
	return ""
}
