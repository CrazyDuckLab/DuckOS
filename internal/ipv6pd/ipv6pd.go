// ipv6pd: downstream IPv6 Prefix Delegation integration. The existing
// RFC 8415 client (internal/dhcpv6) terminates IA_PD leases on the WAN;
// this package consumes the delegated prefix and produces the
// authoritative LAN IPv6 plan: one derived subnet per LAN, validated
// for length/overlap/capacity, with router advertisement and DNS
// coordination rendered into the managed dnsmasq configuration — which
// flows through the existing network Safe Apply (atomic artifacts,
// rollback, restart reconciliation).
//
// The delegation lifecycle maps to the plan: renewal replaces the
// delegated prefix (a changed prefix re-allocates; unchanged reuses the
// plan), expiration/withdrawal clears the LAN prefixes, and
// renumbering is driven by the client's OnLease callback.
package ipv6pd

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/privatefile"
)

var lanIfacePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,14}$`)

// LAN is one downstream network receiving a derived subnet.
type LAN struct {
	Iface string `json:"iface"`
	// Prefix is the derived /LANLen subnet from the delegated prefix.
	Prefix netip.Prefix `json:"prefix"`
}

// State is the durable PD plan.
type State struct {
	SchemaVersion int       `json:"schemaVersion"`
	WANIface      string    `json:"wanIface,omitempty"`
	Delegated     string    `json:"delegated,omitempty"` // delegated prefix (e.g. 2001:db8:f0::/48)
	LANLen        int       `json:"lanLen"`              // derived subnet length (typically 64)
	LANs          []LAN     `json:"lans"`
	DNSServers    []string  `json:"dnsServers,omitempty"` // advertised RDNSS (delegated or configured upstream)
	UpdatedAt     time.Time `json:"updatedAt"`
	Phase         string    `json:"phase"` // delegated | withdrawn | error
	LastError     string    `json:"lastError,omitempty"`
}

// Valid checks the state shape (without the delegated prefix, which
// arrives with the lease).
func (s State) Valid() error {
	if s.SchemaVersion != 1 {
		return errors.New("ipv6pd: unsupported schemaVersion")
	}
	switch s.Phase {
	case "delegated", "withdrawn", "error":
	default:
		return fmt.Errorf("ipv6pd: unknown phase %q", s.Phase)
	}
	if s.LANLen < 48 || s.LANLen > 126 {
		return fmt.Errorf("ipv6pd: LAN prefix length %d is outside 48..126", s.LANLen)
	}
	seen := map[string]bool{}
	for _, l := range s.LANs {
		if !lanIfacePattern.MatchString(l.Iface) {
			return fmt.Errorf("ipv6pd: LAN interface %q is not canonical", l.Iface)
		}
		if seen[l.Iface] {
			return fmt.Errorf("ipv6pd: duplicate LAN interface %s", l.Iface)
		}
		seen[l.Iface] = true
		if s.Phase == "delegated" && (!l.Prefix.IsValid() || l.Prefix.Bits() != s.LANLen) {
			return fmt.Errorf("ipv6pd: LAN %s carries no derived /%d prefix", l.Iface, s.LANLen)
		}
	}
	return nil
}

// Allocate derives one /lanLen subnet per LAN from the delegated
// prefix. Validation: the delegated prefix must be shorter than the
// LAN length, the capacity must cover every LAN, and the derived
// subnets must never overlap (sequential assignment makes that
// structural; the check remains explicit for regeneration paths).
func Allocate(delegated netip.Prefix, lanLen int, ifaces []string) ([]LAN, error) {
	if !delegated.IsValid() || delegated.Addr().Is4() {
		return nil, errors.New("ipv6pd: delegated prefix must be IPv6")
	}
	if delegated.Bits() >= lanLen {
		return nil, fmt.Errorf("ipv6pd: delegated /%d cannot derive /%d subnets", delegated.Bits(), lanLen)
	}
	if lanLen > 64 {
		// SLAAC requires /64 on the LAN; longer prefixes are refused.
		return nil, fmt.Errorf("ipv6pd: /%d LANs cannot run SLAAC (want /64)", lanLen)
	}
	if len(ifaces) == 0 {
		return nil, errors.New("ipv6pd: no LAN interfaces to allocate")
	}
	bits := lanLen - delegated.Bits()
	if bits > 32 || delegated.Bits() > 64 {
		return nil, fmt.Errorf("ipv6pd: /%d with /%d LANs exceeds the supported derivation", delegated.Bits(), lanLen)
	}
	capacity := 1 << uint(bits)
	if len(ifaces) > capacity {
		return nil, fmt.Errorf("ipv6pd: delegated /%d cannot cover %d LANs at /%d (capacity %d)",
			delegated.Bits(), len(ifaces), lanLen, capacity)
	}
	names := append([]string(nil), ifaces...)
	sort.Strings(names)
	lans := make([]LAN, 0, len(names))
	seen := map[netip.Prefix]bool{}
	for i, name := range names {
		sub, err := deriveSubnet(delegated, lanLen, i)
		if err != nil {
			return nil, err
		}
		if seen[sub] {
			return nil, fmt.Errorf("ipv6pd: derived subnet %s overlaps an existing LAN", sub)
		}
		seen[sub] = true
		lans = append(lans, LAN{Iface: name, Prefix: sub})
	}
	return lans, nil
}

// deriveSubnet returns the i-th /lanLen subnet inside the delegated
// prefix. The subnet number is written into the first available bits
// below the delegated prefix length.
// deriveSubnet returns the i-th /lanLen subnet inside the delegated
// prefix: the index occupies the bits immediately above the LAN host
// field, so subnets are sequential and non-overlapping.
func deriveSubnet(delegated netip.Prefix, lanLen, i int) (netip.Prefix, error) {
	raw := delegated.Addr().As16()
	// The subnet number occupies the bits [delegated.Bits(), lanLen)
	// from the MSB — byte-aligned for the /48..//64 shapes the plan
	// supports. Written big-endian into those bytes (Go shifts >= width
	// are zero, so a uint64<<64 trick would silently no-op).
	start := delegated.Bits() / 8
	end := (lanLen + 7) / 8
	if end > 16 {
		end = 16
	}
	for k := end - start - 1; k >= 0; k-- {
		raw[start+k] |= byte(i >> (8 * (end - start - 1 - k)) & 0xff)
	}
	out := netip.AddrFrom16(raw)
	pfx, err := out.Prefix(lanLen)
	if err != nil {
		return netip.Prefix{}, fmt.Errorf("ipv6pd: /%d derivation failed: %w", lanLen, err)
	}
	return pfx, nil
}

// RenderDnsmasq renders the IPv6 RA/DHCPv6/DNS sections for the
// delegated LANs into the managed dnsmasq configuration.
func RenderDnsmasq(s State) string {
	var b strings.Builder
	if s.Phase != "delegated" || len(s.LANs) == 0 {
		return ""
	}
	b.WriteString("# Generated by DuckOS ipv6pd; do not edit.\n")
	b.WriteString("enable-ra\n")
	for _, l := range s.LANs {
		fmt.Fprintf(&b, "interface=%s\n", l.Iface)
		// dnsmasq takes the network address and prefix length as separate fields.
		fmt.Fprintf(&b, "dhcp-range=%s,slaac,ra-names,%d\n", l.Prefix.Masked().Addr().String(), s.LANLen)
	}
	if len(s.DNSServers) > 0 {
		servers := make([]string, 0, len(s.DNSServers))
		for _, d := range s.DNSServers {
			if d != "" {
				servers = append(servers, d)
			}
		}
		if len(servers) > 0 {
			fmt.Fprintf(&b, "dhcp-option=option6:dns-server,%s\n", strings.Join(servers, ","))
		}
	}
	return b.String()
}

// Manager owns the durable PD state and applies lease-driven updates.
// The journal is a private 0600 document; the delegated prefix itself
// is public knowledge inside the router (never a secret).
type Manager struct {
	mu         sync.Mutex
	path       string
	leaseFile  string
	delegated  netip.Prefix
	lanIfaces  []string
	lanSource  func() ([]string, error)
	dnsServers []string
}

// NewManager wires the manager over the private state dir. A static
// lanIfaces list is honoured; SetLANSource replaces it with the
// canonical late-bound source.
func NewManager(dir, leaseFile string, lanIfaces, dnsServers []string) *Manager {
	return &Manager{path: filepath.Join(dir, "ipv6pd.json"), leaseFile: leaseFile, lanIfaces: lanIfaces, dnsServers: dnsServers}
}

func (m *Manager) load() State {
	raw, err := privatefile.Read(m.path, 64<<10)
	if err != nil {
		return State{SchemaVersion: 1, Phase: "withdrawn"}
	}
	var st State
	if json.Unmarshal(raw, &st) != nil {
		return State{SchemaVersion: 1, Phase: "withdrawn"}
	}
	return st
}

func (m *Manager) save(st State) error {
	data, err := json.Marshal(st)
	if err != nil {
		return err
	}
	return privatefile.Write(m.path, data, 64<<10)
}

// SetLANs replaces the static downstream interface list (the network
// journal is authoritative; allocations re-derive on the next lease
// event). SetLANSource supersedes this where the list is dynamic.
func (m *Manager) SetLANs(ifaces []string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.lanIfaces = ifaces
	m.lanSource = nil
}

// SetLANSource installs the canonical late-bound downstream source
// (RA-001): every allocation — automatic lease or operator delegate —
// resolves the list FRESH from this callback, so the automatic
// Ipv6pdService lifecycle and the manual /delegate surface share one
// source of truth. A nil list and a source error are handled honestly
// in ApplyDelegated (withdrawal and error state respectively; never a
// fabricated interface).
func (m *Manager) SetLANSource(fn func() ([]string, error)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.lanSource = fn
}

// resolveLANs reads the current downstream list through the active
// source (late-bound when installed, the static list otherwise).
func (m *Manager) resolveLANs() ([]string, error) {
	if m.lanSource != nil {
		return m.lanSource()
	}
	return m.lanIfaces, nil
}

// sameLANList reports whether the previously allocated downstream set
// matches the freshly resolved one (same interfaces, same order — the
// allocation is positional over the list).
func sameLANList(allocated []LAN, current []string) bool {
	if len(allocated) != len(current) {
		return false
	}
	for i, l := range allocated {
		if l.Iface != current[i] {
			return false
		}
	}
	return true
}

// State returns the current durable plan (copy).
func (m *Manager) State() State {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.load()
}

// ApplyDelegated consumes an IA_PD lease: allocates the LAN subnets,
// journals the plan, and returns the dnsmasq sections to render. A
// prefix change re-allocates (renumbering); an unchanged prefix keeps
// the existing allocation stable.
func (m *Manager) ApplyDelegated(delegated netip.Prefix, lanLen int) (State, error) {
	if !delegated.IsValid() {
		return State{}, errors.New("ipv6pd: delegated prefix is invalid")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	// RA-001: resolve the downstream list FRESH on every lease event —
	// the automatic client lifecycle and the operator delegate surface
	// share this single source, so a journal change (LAN added,
	// removed, or the last LAN deleted) is reflected before any
	// allocation decision.
	lanIfaces, lanErr := m.resolveLANs()
	if lanErr != nil {
		st := State{SchemaVersion: 1, Phase: "error", LastError: "lan source: " + lanErr.Error(), UpdatedAt: time.Now().UTC(), WANIface: m.wanIfaceLocked()}
		_ = m.save(st)
		return st, lanErr
	}
	if len(lanIfaces) == 0 {
		// The last downstream is gone: withdraw honestly. The rendered
		// RA/DHCPv6 sections stop; no fabricated interface, no stale
		// serving plan.
		return m.withdrawLocked("no downstream LAN interfaces configured")
	}
	prev := m.load()
	if prev.Phase == "delegated" && prev.Delegated == delegated.String() && prev.LANLen == lanLen && sameLANList(prev.LANs, lanIfaces) {
		// Stable: same prefix AND the same downstream list — keep the
		// existing allocation. A list change under the same prefix
		// re-allocates below.
		return prev, nil
	}
	lans, err := Allocate(delegated, lanLen, lanIfaces)
	if err != nil {
		st := State{SchemaVersion: 1, Phase: "error", LastError: err.Error(), UpdatedAt: time.Now().UTC(), WANIface: m.wanIfaceLocked()}
		_ = m.save(st)
		return st, err
	}
	st := State{
		SchemaVersion: 1,
		Delegated:     delegated.String(),
		LANLen:        lanLen,
		LANs:          lans,
		DNSServers:    m.dnsServers,
		UpdatedAt:     time.Now().UTC(),
		Phase:         "delegated",
	}
	if err := m.save(st); err != nil {
		return State{}, err
	}
	m.delegated = delegated
	return st, nil
}

// Withdraw handles expiration/withdrawal: the LAN prefixes are cleared
// (the renderer stops emitting IPv6 ranges) and the journal records
// the withdrawal.
func (m *Manager) Withdraw(reason string) (State, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.withdrawLocked(reason)
}

// withdrawLocked is the journal write behind Withdraw; callers that
// already hold m.mu (ApplyDelegated) use it directly.
func (m *Manager) withdrawLocked(reason string) (State, error) {
	st := State{SchemaVersion: 1, Phase: "withdrawn", LastError: reason, UpdatedAt: time.Now().UTC()}
	m.delegated = netip.Prefix{}
	return st, m.save(st)
}

func (m *Manager) wanIfaceLocked() string {
	if st := m.load(); st.Phase == "delegated" {
		return st.WANIface
	}
	return ""
}

// ErrSourceUnavailable reports that the canonical downstream source
// (the network journal) could not be read; the manager surfaces it as
// an honest error state instead of a stale plan.
var ErrSourceUnavailable = errors.New("ipv6pd: canonical LAN source unavailable")

// SameServingPlan reports whether two plan states are semantically
// identical for the downstream runtime: the phase, the delegated
// prefix, the LAN length, the exact LAN allocation (interfaces AND
// prefixes) and the DNS servers. Timestamps and diagnostic fields are
// deliberately excluded — a stable renewal must not churn the network
// transaction pipeline just because the journal was rewritten (RA-004).
func SameServingPlan(a, b State) bool {
	if a.Phase != b.Phase || a.Delegated != b.Delegated || a.LANLen != b.LANLen {
		return false
	}
	if len(a.LANs) != len(b.LANs) || len(a.DNSServers) != len(b.DNSServers) {
		return false
	}
	for i := range a.LANs {
		if a.LANs[i].Iface != b.LANs[i].Iface || a.LANs[i].Prefix != b.LANs[i].Prefix {
			return false
		}
	}
	for i := range a.DNSServers {
		if a.DNSServers[i] != b.DNSServers[i] {
			return false
		}
	}
	return true
}
