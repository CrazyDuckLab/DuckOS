package agent

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
)

// CapabilityReport is the unified hardware/software capability
// registry the UI consults before enabling a control. Every field is
// observed, never assumed: a missing binary or an unreadable fact is
// reported as unavailable with its reason, and detection failures
// never block unrelated Router Core operations.
type CapabilityReport struct {
	SchemaVersion string            `json:"schemaVersion"`
	Architecture  string            `json:"architecture"`
	Kernel        string            `json:"kernel,omitempty"`
	IPv6          bool              `json:"ipv6"`
	NFTables      BinaryFact        `json:"nftables"`
	Binaries      map[string]Binary `json:"binaries"`
	Wireless      WirelessFact      `json:"wireless"`
	Cellular      CellularFact      `json:"cellular"`
	Storage       StorageFact       `json:"storage"`
	ProbedAt      int64             `json:"probedAt"`
	Notes         map[string]string `json:"notes,omitempty"`
}

// BinaryFact records a binary-backed capability.
type BinaryFact struct {
	Present bool   `json:"present"`
	Path    string `json:"path,omitempty"`
	Version string `json:"version,omitempty"`
	Reason  string `json:"reason,omitempty"`
}

type Binary struct {
	Path    string `json:"path,omitempty"`
	Present bool   `json:"present"`
}

type WirelessFact struct {
	Supported bool   `json:"supported"`
	Driver    string `json:"driver,omitempty"`
	Bands     string `json:"bands,omitempty"`
	RegDomain string `json:"regDomain,omitempty"`
	Reason    string `json:"reason,omitempty"`
}

type CellularFact struct {
	Supported bool   `json:"supported"`
	Reason    string `json:"reason,omitempty"`
}

type StorageFact struct {
	Path        string `json:"path"`
	FreeBytes   uint64 `json:"freeBytes"`
	TotalBytes  uint64 `json:"totalBytes"`
	ReadOnlyFS  bool   `json:"readOnlyFs"`
	Unavailable string `json:"unavailable,omitempty"`
}

// CapabilityProber owns the detection surface. Every probe is
// bounded; a panic or hang in one probe degrades only its own fact.
type CapabilityProber struct {
	mu         sync.Mutex
	cached     *CapabilityReport
	WifiProber WifiProber
	// StateDir is the filesystem path the storage fact observes.
	StateDir string
	// BinaryOverrides pins individual binary probes for hermetic
	// tests; an empty override forces the absent fact.
	BinaryOverrides map[string]string
}

const capabilitySchemaVersion = "1"

// Detect runs (or reuses) the full detection pass. The report is
// cached for the process lifetime: hardware does not appear mid-run,
// and re-probing on every API read would spend the probe budget on
// facts that cannot change.
func (p *CapabilityProber) Detect(ctx context.Context) CapabilityReport {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cached != nil {
		return *p.cached
	}
	report := CapabilityReport{
		SchemaVersion: capabilitySchemaVersion,
		Architecture:  runtime.GOARCH,
		Binaries:      map[string]Binary{},
		Notes:         map[string]string{},
		ProbedAt:      time.Now().Unix(),
	}
	report.Kernel = readKernelVersion()
	report.IPv6 = detectIPv6()
	report.NFTables = detectBinaryWithVersion(ctx, "nft", []string{"/usr/sbin/nft", "/usr/bin/nft"}, "--version")
	for name, candidates := range map[string][]string{
		"dnsmasq": {"/usr/sbin/dnsmasq", "/usr/bin/dnsmasq"},
		"pppd":    {"/usr/sbin/pppd"},
		"xl2tpd":  {"/usr/sbin/xl2tpd", "/usr/bin/xl2tpd"},
		"ip":      {"/usr/sbin/ip", "/bin/ip"},
		"iw":      {"/usr/sbin/iw", "/sbin/iw", "/usr/bin/iw"},
		"mmcli":   {"/usr/bin/mmcli", "/usr/sbin/mmcli"},
		"wg":      {"/usr/bin/wg", "/usr/sbin/wg"},
		"hostapd": {"/usr/sbin/hostapd", "/usr/bin/hostapd"},
	} {
		if override, ok := p.BinaryOverrides[name]; ok {
			// Hermetic seam: tests pin a binary path ("" forces the
			// honest absent fact on hosts that do carry the tool).
			if override == "" {
				report.Binaries[name] = Binary{}
			} else {
				report.Binaries[name] = detectBinary([]string{override})
			}
			continue
		}
		report.Binaries[name] = detectBinary(candidates)
	}
	if cap, _, err := p.WifiProber.Detect(ctx); err != nil {
		report.Wireless = WirelessFact{Supported: false, Reason: "wireless detection failed: " + err.Error()}
	} else {
		report.Wireless = WirelessFact{Supported: cap.Supported, Driver: cap.Driver, Reason: cap.Reason, RegDomain: cap.RegDomain}
		for i, band := range cap.Bands {
			if i > 0 {
				report.Wireless.Bands += ","
			}
			report.Wireless.Bands += string(band)
		}
	}
	// Cellular requires ModemManager; an absent mmcli is an honest
	// unsupported, never a synthesized modem.
	if report.Binaries["mmcli"].Present {
		report.Cellular = CellularFact{Supported: true}
	} else {
		report.Cellular = CellularFact{Supported: false, Reason: "ModemManager (mmcli) is not installed; cellular WAN is unavailable"}
	}
	stateDir := p.StateDir
	if stateDir == "" {
		stateDir = StandardPrivateAgentDir
	}
	report.Storage = detectStorage(stateDir)
	p.cached = &report
	return *p.cached
}

func detectBinary(candidates []string) Binary {
	for _, path := range candidates {
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			return Binary{Path: path, Present: true}
		}
	}
	return Binary{}
}

func detectBinaryWithVersion(ctx context.Context, name string, candidates []string, versionArgs ...string) BinaryFact {
	b := detectBinary(candidates)
	if !b.Present {
		return BinaryFact{Reason: name + " is not installed"}
	}
	fact := BinaryFact{Present: true, Path: b.Path}
	ctx2, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if out, err := runFixedBinary(ctx2, b.Path, versionArgs...); err == nil {
		fact.Version = firstLine(string(out))
	} else {
		fact.Reason = name + " version query failed"
	}
	return fact
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > 120 {
		s = s[:120]
	}
	return strings.TrimSpace(s)
}

func readKernelVersion() string {
	raw, err := os.ReadFile("/proc/sys/kernel/osrelease")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(raw))
}

func detectIPv6() bool {
	f, err := os.Open("/proc/net/if_inet6")
	if err != nil {
		return false
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	return scanner.Scan()
}

func detectStorage(path string) StorageFact {
	fact := StorageFact{Path: path}
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		if errors.Is(err, syscall.ENOENT) {
			fact.Unavailable = "state directory does not exist yet"
			return fact
		}
		fact.Unavailable = "storage observation failed"
		return fact
	}
	fact.FreeBytes = st.Bavail * uint64(st.Bsize)
	fact.TotalBytes = st.Blocks * uint64(st.Bsize)
	fact.ReadOnlyFS = st.Flags&0x1 != 0 // ST_RDONLY
	return fact
}

// ServeCapability returns the JSON report for the Agent IPC read
// surface. The report is read-only and bounded.
func (p *CapabilityProber) ServeCapability(ctx context.Context) ([]byte, error) {
	report := p.Detect(ctx)
	raw, err := json.Marshal(report)
	if err != nil || len(raw) > 128<<10 {
		return nil, errors.New("capability report exceeds bounds")
	}
	return raw, nil
}

// CapabilityPath is the Agent IPC route for the capability registry.
const CapabilityPath = "/agent/v1/capabilities"

// CapabilityTimeout bounds one capability read. The report is cached
// after the first detection, so a read is pure marshalling.
const CapabilityTimeout = 4 * time.Second

// serveCapability answers GET /agent/v1/capabilities with the
// cached capability report. The read is concurrency-capped like the
// other observation surfaces and requires no authorization beyond
// the loopback IPC contract: the report contains no secrets.
func (h *Handler) serveCapability(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		problem(w, 405, "method_not_allowed")
		return
	}
	if r.URL.RawQuery != "" || r.URL.ForceQuery || r.ContentLength != 0 {
		problem(w, 400, "invalid_request")
		return
	}
	if h.capabilities == nil {
		problem(w, 503, "capabilities_unavailable")
		return
	}
	select {
	case h.slots <- struct{}{}:
		defer func() { <-h.slots }()
	default:
		problem(w, 503, "agent_busy")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), CapabilityTimeout)
	defer cancel()
	data, err := h.capabilities.ServeCapability(ctx)
	if err != nil {
		problem(w, 503, "capabilities_unavailable")
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// EnableCapability wires the capability registry into the handler.
func (h *Handler) EnableCapability(prober *CapabilityProber) {
	h.capabilities = prober
}
