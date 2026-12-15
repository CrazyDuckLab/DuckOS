// frr/sections.go: typed config models and renderers for the
// VRF (P029), BFD (P033), MPLS-LDP (P036), EVPN (P037) and
// multicast-PIM (P038) routing surfaces. The models extend the
// canonical frr.Config the whole Safe Apply path already drives
// (render → vtysh -C → stage → reload → rollback), so these
// sections inherit the same lifecycle and readback wiring instead
// of introducing a parallel apply path.
//
// The FRR syntax emitted here is the FRR 10.x traditional form:
//
//	vrf <name> ... exit-vrf          (zebra)
//	bfd → profile/peer nodes         (bfdd)
//	mpls ldp → address-family ipv4   (ldpd)
//	router bgp → vni + l2vpn evpn AF (bgpd)
//	router pim → rp address          (pimd)
package frr

import (
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"sort"
	"strings"
)

// VRFRoute is one static route inside a VRF.
type VRFRoute struct {
	Prefix  string `json:"prefix"`
	Nexthop string `json:"nexthop"`
}

// Valid reports whether r is well-formed.
func (r VRFRoute) Valid() error {
	p, err := netip.ParsePrefix(r.Prefix)
	if err != nil || p != p.Masked() {
		return errors.New("frr: canonical route prefix is required")
	}
	if r.Nexthop == "" {
		return errors.New("frr: route nexthop is required")
	}
	if a, err := netip.ParseAddr(r.Nexthop); (err == nil && a.IsValid()) || r.Nexthop == "Null0" || ifNamePattern.MatchString(r.Nexthop) {
		return nil
	}
	return errors.New("frr: route nexthop must be an address, interface, or Null0")
}

// VRF is one zebra VRF definition (P029). Route leaking between
// VRFs stays out of V1: the model declares the VRF, its
// description and its in-VRF static routes only.
type VRF struct {
	Name        string     `json:"name"`
	Description string     `json:"description,omitempty"`
	Routes      []VRFRoute `json:"routes,omitempty"`
}

// Valid reports whether v is well-formed.
func (v VRF) Valid() error {
	if !bgpNamePattern.MatchString(v.Name) {
		return errors.New("frr: vrf name is not canonical")
	}
	if len(v.Description) > 128 || (v.Description != "" && !frrFreeTextPattern.MatchString(v.Description)) {
		return errors.New("frr: vrf description must be one printable line (max 128)")
	}
	for _, r := range v.Routes {
		if err := r.Valid(); err != nil {
			return err
		}
	}
	return nil
}

// BFDProfile is a reusable bfd detect/interval set (P033).
// Intervals are milliseconds; FRR bfdd accepts 10..60000.
type BFDProfile struct {
	Name             string `json:"name"`
	DetectMultiplier int    `json:"detectMultiplier,omitempty"`
	ReceiveInterval  int    `json:"receiveIntervalMs,omitempty"`
	TransmitInterval int    `json:"transmitIntervalMs,omitempty"`
}

// Valid reports whether p is well-formed.
func (p BFDProfile) Valid() error {
	if !bgpNamePattern.MatchString(p.Name) {
		return errors.New("frr: bfd profile name is not canonical")
	}
	if p.DetectMultiplier != 0 && (p.DetectMultiplier < 2 || p.DetectMultiplier > 50) {
		return errors.New("frr: bfd detectMultiplier out of range 2..50")
	}
	for _, v := range [2]int{p.ReceiveInterval, p.TransmitInterval} {
		if v != 0 && (v < 10 || v > 60000) {
			return errors.New("frr: bfd interval out of range 10..60000 ms")
		}
	}
	return nil
}

// BFDPeer is one bfd-monitored remote endpoint.
type BFDPeer struct {
	Address   string `json:"address"`
	Interface string `json:"interface,omitempty"`
	VRF       string `json:"vrf,omitempty"`
	Profile   string `json:"profile,omitempty"`
}

// Valid reports whether p is well-formed.
func (p BFDPeer) Valid() error {
	a, err := netip.ParseAddr(p.Address)
	if err != nil || !a.IsValid() {
		return errors.New("frr: bfd peer address is required")
	}
	if p.Interface != "" && !ifNamePattern.MatchString(p.Interface) {
		return errors.New("frr: bfd peer interface is not canonical")
	}
	if p.VRF != "" && !bgpNamePattern.MatchString(p.VRF) {
		return errors.New("frr: bfd peer vrf is not canonical")
	}
	if p.Profile != "" && !bgpNamePattern.MatchString(p.Profile) {
		return errors.New("frr: bfd peer profile is not canonical")
	}
	return nil
}

// BFDSection is the whole bfd node (P033).
type BFDSection struct {
	Profiles []BFDProfile `json:"profiles,omitempty"`
	Peers    []BFDPeer    `json:"peers,omitempty"`
}

// Valid reports whether s is well-formed.
func (s BFDSection) Valid() error {
	seen := map[string]bool{}
	for _, p := range s.Profiles {
		if err := p.Valid(); err != nil {
			return err
		}
		if seen[p.Name] {
			return errors.New("frr: duplicate bfd profile " + p.Name)
		}
		seen[p.Name] = true
	}
	for _, p := range s.Peers {
		if err := p.Valid(); err != nil {
			return err
		}
	}
	return nil
}

// LDPSection is the mpls ldp node (P036). V1 models the IPv4
// address family: transport address and LDP-enabled interfaces.
// Segment Routing stays out of V1 — the readback surface states
// that instead of implying SR labels.
type LDPSection struct {
	RouterID         string   `json:"routerID,omitempty"`
	TransportAddress string   `json:"transportAddress,omitempty"`
	Interfaces       []string `json:"interfaces,omitempty"`
}

// Valid reports whether l is well-formed.
func (l LDPSection) Valid() error {
	if l.RouterID != "" {
		a, err := netip.ParseAddr(l.RouterID)
		if err != nil || !a.IsValid() || !a.Is4() {
			return errors.New("frr: ldp routerID must be an IPv4 address")
		}
	}
	if l.TransportAddress != "" {
		a, err := netip.ParseAddr(l.TransportAddress)
		if err != nil || !a.IsValid() || !a.Is4() {
			return errors.New("frr: ldp transportAddress must be an IPv4 address")
		}
	}
	for _, ifn := range l.Interfaces {
		if !ifNamePattern.MatchString(ifn) {
			return errors.New("frr: ldp interface is not canonical")
		}
	}
	return nil
}

// EVPNVNI is one VNI advertised through the l2vpn evpn
// address family (P037).
type EVPNVNI struct {
	VNI           uint32   `json:"vni"`
	ImportTargets []string `json:"importTargets,omitempty"`
	ExportTargets []string `json:"exportTargets,omitempty"`
}

var routeTargetPattern = regexp.MustCompile(`^[0-9A-Za-z.]+:[0-9]+$`)

// Valid reports whether v is well-formed.
func (v EVPNVNI) Valid() error {
	if v.VNI == 0 || v.VNI > 16777215 {
		return errors.New("frr: vni out of range 1..16777215")
	}
	for _, rt := range append(append([]string(nil), v.ImportTargets...), v.ExportTargets...) {
		if !routeTargetPattern.MatchString(rt) {
			return errors.New("frr: route target is not canonical: " + rt)
		}
	}
	return nil
}

// BGPEVPN attaches EVPN to a BGP session (P037). The AF is
// rendered inside the same `router bgp` stanza the session
// already owns.
type BGPEVPN struct {
	// AdvertiseAllVNI renders advertise-all-vni in the AF.
	AdvertiseAllVNI bool      `json:"advertiseAllVNI,omitempty"`
	VNIs            []EVPNVNI `json:"vnis,omitempty"`
}

// Valid reports whether e is well-formed.
func (e BGPEVPN) Valid() error {
	seen := map[uint32]bool{}
	for _, v := range e.VNIs {
		if err := v.Valid(); err != nil {
			return err
		}
		if seen[v.VNI] {
			return errors.New("frr: duplicate vni " + fmt.Sprint(v.VNI))
		}
		seen[v.VNI] = true
	}
	return nil
}

// PIMRP is one static rendezvous point (P038).
type PIMRP struct {
	Address string   `json:"address"`
	Groups  []string `json:"groups,omitempty"`
}

// Valid reports whether r is well-formed.
func (r PIMRP) Valid() error {
	a, err := netip.ParseAddr(r.Address)
	if err != nil || !a.IsValid() || !a.Is4() {
		return errors.New("frr: pim rp address must be an IPv4 address")
	}
	for _, g := range r.Groups {
		p, err := netip.ParsePrefix(g)
		if err != nil || p != p.Masked() {
			return errors.New("frr: pim rp group is not a canonical prefix")
		}
	}
	return nil
}

// PIMSection is the multicast surface (P038): static RPs and the
// PIM-SM-enabled interfaces. Anycast-RP and MSDP stay out of V1.
type PIMSection struct {
	RPs        []PIMRP  `json:"rps,omitempty"`
	Interfaces []string `json:"interfaces,omitempty"`
}

// Valid reports whether s is well-formed.
func (s PIMSection) Valid() error {
	for _, rp := range s.RPs {
		if err := rp.Valid(); err != nil {
			return err
		}
	}
	for _, ifn := range s.Interfaces {
		if !ifNamePattern.MatchString(ifn) {
			return errors.New("frr: pim interface is not canonical")
		}
	}
	return nil
}

// ifNamePattern constrains Linux interface names (max 15 chars).
var ifNamePattern = regexp.MustCompile(`^[a-zA-Z0-9._@:-]{1,15}$`)

// renderVRF emits one zebra vrf definition.
func renderVRF(sb *strings.Builder, v VRF) {
	fmt.Fprintf(sb, "vrf %s\n", v.Name)
	if v.Description != "" {
		fmt.Fprintf(sb, " description %s\n", v.Description)
	}
	rs := append([]VRFRoute(nil), v.Routes...)
	sort.Slice(rs, func(i, k int) bool {
		if rs[i].Prefix != rs[k].Prefix {
			return rs[i].Prefix < rs[k].Prefix
		}
		return rs[i].Nexthop < rs[k].Nexthop
	})
	for _, r := range rs {
		fmt.Fprintf(sb, " ip route %s %s\n", r.Prefix, r.Nexthop)
	}
	sb.WriteString("exit-vrf\n!\n")
}

// renderBFD emits the whole bfd node.
func renderBFD(sb *strings.Builder, s BFDSection) {
	sb.WriteString("bfd\n")
	ps := append([]BFDProfile(nil), s.Profiles...)
	sort.Slice(ps, func(i, k int) bool { return ps[i].Name < ps[k].Name })
	for _, p := range ps {
		fmt.Fprintf(sb, " profile %s\n", p.Name)
		if p.DetectMultiplier != 0 {
			fmt.Fprintf(sb, "  detect-multiplier %d\n", p.DetectMultiplier)
		}
		if p.ReceiveInterval != 0 {
			fmt.Fprintf(sb, "  receive-interval %d\n", p.ReceiveInterval)
		}
		if p.TransmitInterval != 0 {
			fmt.Fprintf(sb, "  transmit-interval %d\n", p.TransmitInterval)
		}
		sb.WriteString(" exit\n")
	}
	peers := append([]BFDPeer(nil), s.Peers...)
	sort.Slice(peers, func(i, k int) bool { return peers[i].Address < peers[k].Address })
	for _, p := range peers {
		fmt.Fprintf(sb, " peer %s\n", p.Address)
		if p.Interface != "" {
			fmt.Fprintf(sb, "  interface %s\n", p.Interface)
		}
		if p.VRF != "" {
			fmt.Fprintf(sb, "  vrf %s\n", p.VRF)
		}
		if p.Profile != "" {
			fmt.Fprintf(sb, "  profile %s\n", p.Profile)
		}
		sb.WriteString(" exit\n")
	}
	sb.WriteString("!\n")
}

// renderLDP emits the mpls ldp node (IPv4 address family).
func renderLDP(sb *strings.Builder, l LDPSection) {
	sb.WriteString("mpls ldp\n")
	if l.RouterID != "" {
		fmt.Fprintf(sb, " router id %s\n", l.RouterID)
	}
	sb.WriteString(" address-family ipv4\n")
	if l.TransportAddress != "" {
		fmt.Fprintf(sb, "  transport-address %s\n", l.TransportAddress)
	}
	ifs := append([]string(nil), l.Interfaces...)
	sort.Strings(ifs)
	for _, ifn := range ifs {
		fmt.Fprintf(sb, "  interface %s\n", ifn)
	}
	sb.WriteString(" exit\n")
	sb.WriteString("!\n")
}

// renderEVPN emits the vni nodes and the l2vpn evpn address
// family inside a router bgp stanza.
func renderEVPN(sb *strings.Builder, e *BGPEVPN, neighbors []Neighbor) {
	vnis := append([]EVPNVNI(nil), e.VNIs...)
	sort.Slice(vnis, func(i, k int) bool { return vnis[i].VNI < vnis[k].VNI })
	for _, v := range vnis {
		fmt.Fprintf(sb, " vni %d\n", v.VNI)
		imps := append([]string(nil), v.ImportTargets...)
		sort.Strings(imps)
		for _, rt := range imps {
			fmt.Fprintf(sb, "  route-target import %s\n", rt)
		}
		exps := append([]string(nil), v.ExportTargets...)
		sort.Strings(exps)
		for _, rt := range exps {
			fmt.Fprintf(sb, "  route-target export %s\n", rt)
		}
		sb.WriteString(" exit\n")
	}
	sb.WriteString(" address-family l2vpn evpn\n")
	for _, n := range neighbors {
		fmt.Fprintf(sb, "  neighbor %s activate\n", n.Address)
	}
	if e.AdvertiseAllVNI {
		sb.WriteString("  advertise-all-vni\n")
	}
	sb.WriteString(" exit-address-family\n")
}

// renderPIM emits the router pim node and the PIM-SM
// interface stanzas.
func renderPIM(sb *strings.Builder, s PIMSection) {
	sb.WriteString("router pim\n")
	rps := append([]PIMRP(nil), s.RPs...)
	sort.Slice(rps, func(i, k int) bool { return rps[i].Address < rps[k].Address })
	for _, rp := range rps {
		if len(rp.Groups) == 0 {
			fmt.Fprintf(sb, " rp address %s\n", rp.Address)
			continue
		}
		gs := append([]string(nil), rp.Groups...)
		sort.Strings(gs)
		for _, g := range gs {
			fmt.Fprintf(sb, " rp address %s %s\n", rp.Address, g)
		}
	}
	sb.WriteString("!\n")
	ifs := append([]string(nil), s.Interfaces...)
	sort.Strings(ifs)
	for _, ifn := range ifs {
		fmt.Fprintf(sb, "interface %s\n ip pim sm\n!\n", ifn)
	}
}
