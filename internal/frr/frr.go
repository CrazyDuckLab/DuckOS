// frr/frr.go: V1 FRR real-runtime
// integration. The package owns the typed
// configuration model, the renderer that
// produces an FRR-compatible frr.conf
// fragment, the validator, the lifecycle
// (render / validate / start / reload /
// stop / rollback), the runtime state
// collector, and the typed diagnostics.
//
// DuckOS owns the intent; the runtime
// surfaces the model. The package does not
// shell out; it builds the config text in
// memory and exposes typed entry points
// the privileged Agent uses to drive
// vtysh / frr-reload / etc.
package frr

import (
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// Daemon is the FRR daemon kind.
type Daemon string

const (
	DaemonZebra  Daemon = "zebra"
	DaemonBGP    Daemon = "bgpd"
	DaemonOSPF   Daemon = "ospfd"
	DaemonOSPF6  Daemon = "ospfd6"
	DaemonISIS   Daemon = "isisd"
	DaemonRIP    Daemon = "ripd"
	DaemonRIPNG  Daemon = "ripngd"
	DaemonBFD    Daemon = "bfdd"
	DaemonStatic Daemon = "staticd"
	DaemonLDP    Daemon = "ldpd"
	DaemonPIM    Daemon = "pimd"
)

// Valid reports whether d is known.
func (d Daemon) Valid() bool {
	switch d {
	case DaemonZebra, DaemonBGP, DaemonOSPF, DaemonOSPF6,
		DaemonISIS, DaemonRIP, DaemonRIPNG, DaemonBFD, DaemonStatic,
		DaemonLDP, DaemonPIM:
		return true
	}
	return false
}

// AS is the autonomous-system number.
type AS uint32

// Neighbor is a typed BGP / OSPF neighbor.
type Neighbor struct {
	Address   string `json:"address"`
	RemoteAS  AS     `json:"remoteAS,omitempty"`
	Interface string `json:"interface,omitempty"`
	EBGP      bool   `json:"ebgp,omitempty"`
	Password  string `json:"password,omitempty"`
	// Description is a free-form label.
	Description string `json:"description,omitempty"`
}

// Valid reports whether n is well-formed.
func (n Neighbor) Valid() error {
	if !validNeighborAddress(n.Address) {
		return errors.New("frr: neighbor address must be an IP or a canonical interface name")
	}
	if n.RemoteAS > 4294967295 {
		return errors.New("frr: remoteAS out of range")
	}
	if n.Password != "" && !frrPasswordPattern.MatchString(n.Password) {
		return errors.New("frr: neighbor password must be printable non-whitespace (max 80)")
	}
	if n.Description != "" && !frrFreeTextPattern.MatchString(n.Description) {
		return errors.New("frr: neighbor description must be one printable line (max 128)")
	}
	return nil
}

// Network is a network to advertise.
type Network struct {
	Prefix string `json:"prefix"`
}

// Valid reports whether n is well-formed.
func (n Network) Valid() error {
	if p, err := netip.ParsePrefix(n.Prefix); err != nil || p != p.Masked() {
		return errors.New("frr: canonical network prefix is required")
	}
	return nil
}

// BGPSession is a complete BGP session.
type BGPSession struct {
	Name        string     `json:"name"`
	LocalAS     AS         `json:"localAS"`
	RouterID    string     `json:"routerID"`
	Networks    []Network  `json:"networks,omitempty"`
	Neighbors   []Neighbor `json:"neighbors,omitempty"`
	IPv4Unicast bool       `json:"ipv4Unicast,omitempty"`
	IPv6Unicast bool       `json:"ipv6Unicast,omitempty"`
	// Communities toggle the acceptance of
	// standard / extended / large communities.
	StandardCommunity    bool `json:"standardCommunity,omitempty"`
	ExtendedCommunity    bool `json:"extendedCommunity,omitempty"`
	LargeCommunity       bool `json:"largeCommunity,omitempty"`
	RouteReflector       bool `json:"routeReflector,omitempty"`
	RouteReflectorClient bool `json:"routeReflectorClient,omitempty"`
	// EBGPPolicyNo renders "bgp ebgp-requires-policy no": FRR 10.x
	// enables the eBGP policy requirement by default, which silently
	// discards every update to/from an eBGP neighbor that has no
	// route-map — the session looks Established while zero prefixes
	// flow (live witness: the A/B pair over WG showed (Policy) in
	// State/PfxRcd on both ends). The knob is the documented FRR
	// toggle for lab/test pairs without explicit policy.
	EBGPPolicyNo    bool `json:"ebgpPolicyNo,omitempty"`
	GracefulRestart bool `json:"gracefulRestart,omitempty"`
	MultipathRelax  bool `json:"multipathRelax,omitempty"`
	AddPath         bool `json:"addPath,omitempty"`
	MaxPrefix       int  `json:"maxPrefix,omitempty"`
	RPKIOut         bool `json:"rpkiOut,omitempty"`
	// EVPN attaches the l2vpn evpn address family (P037).
	EVPN *BGPEVPN `json:"evpn,omitempty"`
}

var bgpNamePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`)

// Renderer-safety patterns. frr.conf is line-oriented and consumed by
// `vtysh -f`, so every interpolated free-form field must reject line
// breaks and control characters — otherwise a crafted description or
// password injects arbitrary configuration lines that survive reboots
// (they are persisted in the durable store and re-rendered on boot).
var (
	// frrFreeTextPattern bounds one-line free text (descriptions):
	// printable, no quotes-style surprises beyond FRR's own, and
	// never a control character.
	frrFreeTextPattern = regexp.MustCompile(`^[^\x00-\x1f\x7f]{0,128}$`)
	// frrPasswordPattern bounds BGP/OSPF passwords: printable
	// non-whitespace (the renderer emits them space-delimited).
	frrPasswordPattern = regexp.MustCompile(`^[!-~]{1,80}$`)
	// frrInterfacePattern is the Linux interface-name shape used for
	// neighbor/unnumbered and passive-interface fields.
	frrInterfacePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,15}$`)
	// frrAreaPattern accepts an OSPF area ID as a dotted quad or a
	// plain number, and nothing else.
	frrAreaPattern = regexp.MustCompile(`^([0-9]{1,10}|[0-9]{1,3}(\.[0-9]{1,3}){3})$`)
	// frrRedistributeAllowed is the conservative source allowlist for
	// `redistribute <source>` lines.
	frrRedistributeAllowed = map[string]bool{
		"bgp": true, "connected": true, "kernel": true, "static": true,
		"ospf": true, "ospf6": true, "rip": true, "ripng": true,
		"isis": true, "nhrp": true, "table": true,
	}
	// frrPathPattern bounds log-file style absolute paths: no
	// traversal escapes beyond canonical segments.
	frrPathPattern = regexp.MustCompile(`^/[a-zA-Z0-9._/-]{0,200}$`)
)

// validNeighborAddress accepts a parser IP or a canonical Linux
// interface name (unnumbered neighbors).
func validNeighborAddress(s string) bool {
	if s == "" {
		return false
	}
	if _, err := netip.ParseAddr(s); err == nil {
		return true
	}
	return frrInterfacePattern.MatchString(s)
}

// Valid reports whether b is well-formed.
func (b BGPSession) Valid() error {
	if !bgpNamePattern.MatchString(b.Name) {
		return errors.New("frr: bgp name is not canonical")
	}
	if b.LocalAS == 0 {
		return errors.New("frr: localAS is required")
	}
	if b.IPv4Unicast == false && b.IPv6Unicast == false {
		return errors.New("frr: at least one address family is required")
	}
	for _, n := range b.Networks {
		if err := n.Valid(); err != nil {
			return err
		}
	}
	for _, n := range b.Neighbors {
		if err := n.Valid(); err != nil {
			return err
		}
	}
	if b.EVPN != nil {
		if err := b.EVPN.Valid(); err != nil {
			return err
		}
	}
	return nil
}

// OSPFArea is an OSPF area.
type OSPFArea struct {
	ID       string    `json:"id"`
	Stub     bool      `json:"stub,omitempty"`
	NSSA     bool      `json:"nssa,omitempty"`
	Networks []Network `json:"networks,omitempty"`
}

// Valid reports whether a is well-formed.
func (a OSPFArea) Valid() error {
	if !frrAreaPattern.MatchString(a.ID) {
		return errors.New("frr: ospf area id must be a dotted quad or a number")
	}
	for _, n := range a.Networks {
		if err := n.Valid(); err != nil {
			return err
		}
	}
	return nil
}

// OSPFInstance is an OSPF instance.
type OSPFInstance struct {
	Name         string     `json:"name"`
	RouterID     string     `json:"routerID"`
	Areas        []OSPFArea `json:"areas,omitempty"`
	Passive      []string   `json:"passive,omitempty"`
	Redistribute string     `json:"redistribute,omitempty"`
}

// Valid reports whether o is well-formed.
func (o OSPFInstance) Valid() error {
	if !bgpNamePattern.MatchString(o.Name) {
		return errors.New("frr: ospf name is not canonical")
	}
	if o.RouterID == "" {
		return errors.New("frr: ospf routerID is required")
	}
	if addr, err := netip.ParseAddr(o.RouterID); err != nil || !addr.Is4() {
		return errors.New("frr: ospf routerID must be an IPv4 address")
	}
	for _, p := range o.Passive {
		if !frrInterfacePattern.MatchString(p) {
			return errors.New("frr: ospf passive-interface must be a canonical interface name: " + p)
		}
	}
	if o.Redistribute != "" && !frrRedistributeAllowed[o.Redistribute] {
		return errors.New("frr: ospf redistribute source is unknown: " + o.Redistribute)
	}
	for _, a := range o.Areas {
		if err := a.Valid(); err != nil {
			return err
		}
	}
	return nil
}

// Config is the typed FRR configuration.
type Config struct {
	Daemons []Daemon       `json:"daemons"`
	BGP     []BGPSession   `json:"bgp,omitempty"`
	OSPF    []OSPFInstance `json:"ospf,omitempty"`
	// VRF (P029), BFD (P033), LDP (P036), PIM (P038) extend the
	// canonical config; the sections render into the same
	// frr.conf the Safe Apply path stages and reloads.
	VRF []VRF       `json:"vrf,omitempty"`
	BFD *BFDSection `json:"bfd,omitempty"`
	LDP *LDPSection `json:"ldp,omitempty"`
	PIM *PIMSection `json:"pim,omitempty"`
	// RouteMaps (P034 "Route Filters / Redistribution") extend the
	// canonical config: route-map stanzas the BGP/OSPF sections can
	// reference by name. The P034 editor edits them through the FRR
	// transactional channel like every other routing section.
	RouteMaps []RouteMap `json:"routeMaps,omitempty"`
	LogFile   string     `json:"logFile,omitempty"`
}

// RouteMap is one FRR route-map stanza: "route-map <name> <action> <seq>"
// with at most one match clause (an ip address prefix-list) and at most
// one set clause. The P034 columns "Map; match; action" map to these
// fields directly.
type RouteMap struct {
	Name            string `json:"name"`
	Action          string `json:"action"` // "permit" | "deny"
	Seq             int    `json:"seq"`
	MatchPrefixList string `json:"matchPrefixList"`
	Set             string `json:"set,omitempty"`
}

var routeMapNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// clauseSafe rejects the characters that would break the frr.conf line
// structure (newlines, comment markers, exclamation separators).
func clauseSafe(s string) bool {
	if len(s) > 128 {
		return false
	}
	return !strings.ContainsAny(s, "\n\r!#")
}

// Valid enforces the per-stanza contract.
func (r RouteMap) Valid() error {
	if !routeMapNamePattern.MatchString(r.Name) {
		return errors.New("frr: route-map name is not canonical")
	}
	if r.Action != "permit" && r.Action != "deny" {
		return errors.New("frr: route-map action must be permit or deny")
	}
	if r.Seq < 1 || r.Seq > 65535 {
		return errors.New("frr: route-map seq out of range")
	}
	if !clauseSafe(r.MatchPrefixList) {
		return errors.New("frr: route-map match clause is not safe")
	}
	if r.Set != "" && !clauseSafe(r.Set) {
		return errors.New("frr: route-map set clause is not safe")
	}
	return nil
}

// Valid reports whether c is well-formed.
func (c Config) Valid() error {
	if len(c.Daemons) == 0 {
		return errors.New("frr: at least one daemon is required")
	}
	if c.LogFile != "" && (!frrPathPattern.MatchString(c.LogFile) || strings.Contains(c.LogFile, "..")) {
		return errors.New("frr: logFile must be an absolute canonical path")
	}
	for _, d := range c.Daemons {
		if !d.Valid() {
			return errors.New("frr: unknown daemon: " + string(d))
		}
	}
	for _, b := range c.BGP {
		if err := b.Valid(); err != nil {
			return err
		}
	}
	for _, o := range c.OSPF {
		if err := o.Valid(); err != nil {
			return err
		}
	}
	seenRM := map[string]bool{}
	for _, rm := range c.RouteMaps {
		if err := rm.Valid(); err != nil {
			return err
		}
		key := rm.Name + "/" + fmt.Sprint(rm.Seq)
		if seenRM[key] {
			return errors.New("frr: duplicate route-map name/seq: " + key)
		}
		seenRM[key] = true
	}
	names := map[string]bool{}
	for _, v := range c.VRF {
		if err := v.Valid(); err != nil {
			return err
		}
		if names[v.Name] {
			return errors.New("frr: duplicate vrf " + v.Name)
		}
		names[v.Name] = true
	}
	if c.BFD != nil {
		if err := c.BFD.Valid(); err != nil {
			return err
		}
	}
	if c.LDP != nil {
		if err := c.LDP.Valid(); err != nil {
			return err
		}
	}
	if c.PIM != nil {
		if err := c.PIM.Valid(); err != nil {
			return err
		}
	}
	return nil
}

// Render produces the FRR frr.conf text.
// The output is deterministic: the same
// Config always produces the same bytes,
// sorted by section / session / neighbor /
// network.
func Render(c Config) (string, error) {
	if err := c.Valid(); err != nil {
		return "", err
	}
	var sb strings.Builder
	sb.WriteString("! DuckOS-generated frr.conf\n")
	sb.WriteString("! Do not edit by hand.\n")
	// frr defaults traditional: keep legacy syntax
	// (no dataplane / no yang). The runtime is the
	// canonical owner of which daemons run; the
	// frr.conf declares the configuration the
	// daemons load after they start. FRR 10.x
	// auto-discovers the daemons to run from the
	// frr.conf; we do NOT need "zebra=yes" /
	// "bgpd=yes" stubs (those cause parser errors
	// on FRR 10).
	sb.WriteString("frr defaults traditional\n")
	// log file is optional; the runtime's daemon
	// logs already redirect to <sockDir>/{zebra,bgpd}.log.
	if c.LogFile != "" {
		fmt.Fprintf(&sb, "log file %s informational\n", c.LogFile)
	}
	sb.WriteString("!\n")
	// Sort BGP sessions by name for deterministic
	// output (the canonical regression witness).
	bgp := append([]BGPSession(nil), c.BGP...)
	sort.Slice(bgp, func(i, k int) bool { return bgp[i].Name < bgp[k].Name })
	for _, b := range bgp {
		renderBGP(&sb, b)
	}
	// Route-map stanzas sort by (name, seq); FRR evaluates matches in
	// sequence order, so the deterministic render pins that order too.
	rms := append([]RouteMap(nil), c.RouteMaps...)
	sort.SliceStable(rms, func(i, k int) bool {
		if rms[i].Name != rms[k].Name {
			return rms[i].Name < rms[k].Name
		}
		return rms[i].Seq < rms[k].Seq
	})
	for _, rm := range rms {
		fmt.Fprintf(&sb, "route-map %s %s %d\n", rm.Name, rm.Action, rm.Seq)
		if rm.MatchPrefixList != "" {
			fmt.Fprintf(&sb, " match ip address prefix-list %s\n", rm.MatchPrefixList)
		}
		if rm.Set != "" {
			fmt.Fprintf(&sb, " set %s\n", rm.Set)
		}
		sb.WriteString("!\n")
	}
	ospf := append([]OSPFInstance(nil), c.OSPF...)
	sort.Slice(ospf, func(i, k int) bool { return ospf[i].Name < ospf[k].Name })
	for _, o := range ospf {
		renderOSPF(&sb, o)
	}
	vrfs := append([]VRF(nil), c.VRF...)
	sort.Slice(vrfs, func(i, k int) bool { return vrfs[i].Name < vrfs[k].Name })
	for _, v := range vrfs {
		renderVRF(&sb, v)
	}
	if c.BFD != nil {
		renderBFD(&sb, *c.BFD)
	}
	if c.LDP != nil {
		renderLDP(&sb, *c.LDP)
	}
	if c.PIM != nil {
		renderPIM(&sb, *c.PIM)
	}
	return sb.String(), nil
}

// renderBGP emits a single FRR "router bgp <as>" stanza.
// FRR 10.x rejects the legacy "router bgp <as> <name>"
// form (the session name is a DuckOS-only concept,
// not an FRR router-id), so we emit only the AS.
//
// remote-as belongs to router mode; activate/maximum-prefix belong to
// address-family mode. Mixing them implicitly exits the AF in FRR 10.
func renderBGP(sb *strings.Builder, b BGPSession) {
	fmt.Fprintf(sb, "router bgp %d\n", b.LocalAS)
	if b.RouterID != "" {
		fmt.Fprintf(sb, " bgp router-id %s\n", b.RouterID)
	}
	if b.EBGPPolicyNo {
		// FRR 10.x syntax: the no-form disables the policy requirement.
		sb.WriteString(" no bgp ebgp-requires-policy\n")
	}
	ns := append([]Neighbor(nil), b.Neighbors...)
	sort.Slice(ns, func(i, k int) bool { return ns[i].Address < ns[k].Address })
	for _, n := range ns {
		fmt.Fprintf(sb, " neighbor %s remote-as %d\n", n.Address, n.RemoteAS)
	}
	if b.IPv4Unicast {
		sb.WriteString(" address-family ipv4 unicast\n")
		for _, n := range b.Networks {
			if p, err := netip.ParsePrefix(n.Prefix); err == nil && p.Addr().Is4() {
				fmt.Fprintf(sb, "  network %s\n", n.Prefix)
			}
		}
		// Sort neighbors by address; FRR requires
		// neighbor X remote-as BEFORE neighbor X
		// activate (parser order matters).
		for _, n := range ns {
			fmt.Fprintf(sb, "  neighbor %s activate\n", n.Address)
		}
		if b.MaxPrefix > 0 {
			for _, n := range ns {
				fmt.Fprintf(sb, "  neighbor %s maximum-prefix %d\n", n.Address, b.MaxPrefix)
			}
		}
		sb.WriteString(" exit-address-family\n")
	}
	if b.IPv6Unicast {
		sb.WriteString(" address-family ipv6 unicast\n")
		for _, n := range b.Networks {
			if p, err := netip.ParsePrefix(n.Prefix); err == nil && p.Addr().Is6() {
				fmt.Fprintf(sb, "  network %s\n", n.Prefix)
			}
		}
		for _, n := range ns {
			fmt.Fprintf(sb, "  neighbor %s activate\n", n.Address)
			if b.MaxPrefix > 0 {
				fmt.Fprintf(sb, "  neighbor %s maximum-prefix %d\n", n.Address, b.MaxPrefix)
			}
		}
		sb.WriteString(" exit-address-family\n")
	}
	if b.EVPN != nil {
		renderEVPN(sb, b.EVPN, ns)
	}
	// Neighbors at the bgp level (only non-AF
	// settings that FRR 10.x still honours).
	for _, n := range ns {
		if n.Description != "" {
			fmt.Fprintf(sb, " neighbor %s description %s\n", n.Address, n.Description)
		}
		if n.Password != "" {
			fmt.Fprintf(sb, " neighbor %s password %s\n", n.Address, n.Password)
		}
		if n.EBGP {
			fmt.Fprintf(sb, " neighbor %s ebgp-multihop\n", n.Address)
		}
	}
	if b.RouteReflector {
		sb.WriteString(" bgp route-reflector allow-outbound-policy\n")
	}
	if b.RPKIOut {
		sb.WriteString(" bgp rpki server tcp 1.1.1.1 port 323\n")
	}
	sb.WriteString("exit\n!\n")
}

func renderOSPF(sb *strings.Builder, o OSPFInstance) {
	fmt.Fprintf(sb, "router ospf %s\n", o.Name)
	if o.RouterID != "" {
		fmt.Fprintf(sb, " ospf router-id %s\n", o.RouterID)
	}
	as := append([]OSPFArea(nil), o.Areas...)
	sort.Slice(as, func(i, k int) bool { return as[i].ID < as[k].ID })
	for _, a := range as {
		fmt.Fprintf(sb, " area %s\n", a.ID)
		ns := append([]Network(nil), a.Networks...)
		sort.Slice(ns, func(i, k int) bool { return ns[i].Prefix < ns[k].Prefix })
		for _, n := range ns {
			fmt.Fprintf(sb, "  network %s\n", n.Prefix)
		}
		if a.Stub {
			sb.WriteString("  stub\n")
		}
		if a.NSSA {
			sb.WriteString("  nssa\n")
		}
	}
	ps := append([]string(nil), o.Passive...)
	sort.Strings(ps)
	for _, p := range ps {
		fmt.Fprintf(sb, " passive-interface %s\n", p)
	}
	if o.Redistribute != "" {
		fmt.Fprintf(sb, " redistribute %s\n", o.Redistribute)
	}
	sb.WriteString("!\n")
}

// State is the runtime state.
type State struct {
	At         time.Time `json:"at"`
	LastReload time.Time `json:"lastReload"`
	LastError  string    `json:"lastError,omitempty"`
	// SessionsEstablished is the number of
	// BGP / OSPF sessions currently up.
	SessionsEstablished int `json:"sessionsEstablished"`
	// RoutesInstalled is the number of routes
	// in the FIB.
	RoutesInstalled int `json:"routesInstalled"`
}

// LifecycleEvent is one entry in the
// lifecycle history.
type LifecycleEvent struct {
	At     time.Time `json:"at"`
	Action string    `json:"action"`
	Actor  string    `json:"actor"`
	Result string    `json:"result"`
	Detail string    `json:"detail,omitempty"`
}

const MaxLifecycle = 256

// Manager is the FRR lifecycle store.
// Manager is goroutine-safe.
type Manager struct {
	mu       sync.Mutex
	config   Config
	previous Config
	history  []LifecycleEvent
	clock    func() time.Time
	path     string
}

// NewManager returns an empty manager.
func NewManager(clock func() time.Time) *Manager {
	if clock == nil {
		clock = time.Now
	}
	return &Manager{clock: clock}
}

// Set replaces the candidate config. The
// previous config is retained for rollback.
func (m *Manager) Set(c Config) error {
	if err := c.Valid(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.persist(c, m.config); err != nil {
		return err
	}
	m.previous = m.config
	m.config = c
	m.history = append(m.history, LifecycleEvent{At: m.clock().UTC(), Action: "set", Result: "ok"})
	if len(m.history) > MaxLifecycle {
		m.history = m.history[len(m.history)-MaxLifecycle:]
	}
	return nil
}

// WantsDaemon reports whether the current config
// declares the daemon d. The runtime uses it to decide
// which FRR daemons to start through the launcher.
func (m *Manager) WantsDaemon(d Daemon) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, x := range m.config.Daemons {
		if x == d {
			return true
		}
	}
	return false
}

// Render returns the rendered config text.
func (m *Manager) Render() (string, error) {
	m.mu.Lock()
	c := m.config
	m.mu.Unlock()
	return Render(c)
}

// Rollback restores the previous config.
// The previous config is rotated out so a
// double Rollback returns an error.
func (m *Manager) Rollback(reason string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.previous.Daemons == nil {
		return errors.New("frr: no previous config to roll back to")
	}
	if err := m.persist(m.previous, Config{}); err != nil {
		return err
	}
	m.config = m.previous
	m.previous = Config{}
	m.history = append(m.history, LifecycleEvent{At: m.clock().UTC(), Action: "rollback", Result: "ok", Detail: reason})
	if len(m.history) > MaxLifecycle {
		m.history = m.history[len(m.history)-MaxLifecycle:]
	}
	return nil
}

// History returns a copy of the lifecycle
// history, newest first.
func (m *Manager) History() []LifecycleEvent {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]LifecycleEvent, len(m.history))
	copy(out, m.history)
	sort.SliceStable(out, func(i, k int) bool { return out[i].At.After(out[k].At) })
	return out
}
