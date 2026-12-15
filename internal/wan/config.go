// wan/config.go: beta.4 WAN configuration validation and
// observed-state collection.
//
// The Provider model (provider.go) is the declared intent.
// This file adds:
//
//   - strict validation for the DHCP / static IPv4 modes
//     (the two modes the beta.4 milestone commits to)
//   - the Observation type: what the kernel actually reports
//     (link state, addresses, default route) — deliberately
//     distinct from configuration
//
// LIVE APPLY IS NOT IMPLEMENTED on this milestone: mutating
// a live WAN uplink is a 🔴 РИСК operation that must go
// through the managed-routing enrollment flow (networkd) and
// Safe Apply. The IPC surface stages configuration and
// observes state; it refuses to imply that a staged provider
// is active.
package wan

import (
	"errors"
	"fmt"
	"net/netip"
	"strings"
)

// MaxDNSServers bounds the DNS list of a static config.
const MaxDNSServers = 8

// ValidStatic checks the static sub-configuration: address
// CIDR (masked), gateway IP in the same family, DNS servers
// bounded and parseable.
func (s StaticConfig) Valid() error {
	if s.Address == "" {
		return errors.New("wan: static address is required")
	}
	p, err := netip.ParsePrefix(s.Address)
	if err != nil {
		return fmt.Errorf("wan: static address is not a CIDR prefix: %w", err)
	}
	if p != p.Masked() {
		return errors.New("wan: static address prefix is not masked")
	}
	if p.Addr().IsLoopback() || p.Addr().IsMulticast() || p.Addr().IsUnspecified() {
		return errors.New("wan: static address is not a usable unicast address")
	}
	if s.Gateway != "" {
		gw, err := netip.ParseAddr(s.Gateway)
		if err != nil {
			return fmt.Errorf("wan: gateway is not an IP address: %w", err)
		}
		if gw.Is4() != p.Addr().Is4() {
			return errors.New("wan: gateway address family differs from the address")
		}
		if gw.IsLoopback() || gw.IsMulticast() || gw.IsUnspecified() {
			return errors.New("wan: gateway is not a usable address")
		}
	}
	if len(s.DNSServers) > MaxDNSServers {
		return errors.New("wan: too many DNS servers")
	}
	for _, dns := range s.DNSServers {
		addr, err := netip.ParseAddr(dns)
		if err != nil {
			return fmt.Errorf("wan: DNS server %q is not an IP address", dns)
		}
		if addr.IsMulticast() || addr.IsUnspecified() {
			return errors.New("wan: DNS server is not a usable address")
		}
	}
	return nil
}

// ValidProviderComplete is the mode-aware full validation
// used when staging a provider: it adds the per-mode
// exclusivity checks the base Valid() leaves open.
func ValidProviderComplete(p Provider) error {
	if err := p.Valid(); err != nil {
		return err
	}
	switch p.Mode {
	case ModeDHCP:
		if p.Static != nil {
			return errors.New("wan: mode=dhcp must not carry a static config")
		}
		if p.PPPoE != nil || p.L2TP != nil {
			return errors.New("wan: mode=dhcp must not carry tunnel configs")
		}
	case ModeStatic:
		if p.PPPoE != nil || p.L2TP != nil {
			return errors.New("wan: mode=static must not carry tunnel configs")
		}
		if err := p.Static.Valid(); err != nil {
			return err
		}
	case ModePPPoE:
		if p.Static != nil || p.L2TP != nil {
			return errors.New("wan: mode=pppoe must not carry static or L2TP configs")
		}
		if len(p.PPPoE.Username) > 128 {
			return errors.New("wan: PPPoE username too long")
		}
		if p.MTU.MTU != 0 && (p.MTU.MTU < 576 || p.MTU.MTU > 1500) {
			return errors.New("wan: PPPoE MTU outside the 576..1500 tunnel budget")
		}
		if p.MTU.MRU != 0 && (p.MTU.MRU < 576 || p.MTU.MRU > 1500) {
			return errors.New("wan: PPPoE MRU outside the 576..1500 tunnel budget")
		}
		if p.PPPoE.Keepalive < 0 || p.PPPoE.Keepalive > 86400 {
			return errors.New("wan: PPPoE keepalive out of bounds")
		}
	case ModeCellular:
		if p.Static != nil || p.PPPoE != nil || p.L2TP != nil {
			return errors.New("wan: mode=cellular must not carry static or tunnel configs")
		}
		// The Link must name the netdev the modem reports as its
		// (net) port; ModemManager owns addressing, so no static
		// config and no DHCP are composed.
	case ModeL2TP:
		if p.Static != nil || p.PPPoE != nil {
			return errors.New("wan: mode=l2tp must not carry static or PPPoE configs")
		}
		// L2TP/IPsec is deliberately unsupported: a pre-shared key
		// request means IPsec transport encryption, which DuckOS
		// does not implement. Refuse instead of silently ignoring.
		if p.L2TP.PSKRef != "" {
			return errors.New("wan: L2TP/IPsec (pre-shared key) is not supported; only plain L2TPv2 over UDP")
		}
		if err := validL2TPServer(p.L2TP.Server); err != nil {
			return err
		}
		if len(p.L2TP.Username) > 128 {
			return errors.New("wan: L2TP username too long")
		}
		if p.MTU.MTU != 0 && (p.MTU.MTU < 576 || p.MTU.MTU > 1460) {
			return errors.New("wan: L2TP MTU outside the 576..1460 tunnel budget")
		}
		if p.L2TP.Keepalive < 0 || p.L2TP.Keepalive > 86400 {
			return errors.New("wan: L2TP keepalive out of bounds")
		}
	}
	return nil
}

// validL2TPServer accepts an IP literal or a hostname for the LNS
// address; the value is written into rendered xl2tpd configuration
// and must be injection-safe.
func validL2TPServer(server string) error {
	if server == "" || len(server) > 253 {
		return errors.New("wan: L2TP server must be an IP address or hostname (1..253 chars)")
	}
	for _, label := range strings.Split(server, ".") {
		if label == "" {
			return errors.New("wan: L2TP server has an empty label")
		}
		for _, r := range label {
			switch {
			case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-':
			default:
				return fmt.Errorf("wan: L2TP server label contains invalid character %q", r)
			}
		}
	}
	return nil
}

// Observation is the kernel-reported state of one link.
// Every field is observed truth, never configuration.
type Observation struct {
	Link     string   `json:"link"`
	Up       bool     `json:"up"`
	MTU      int      `json:"mtu"`
	Hardware string   `json:"hardware,omitempty"`
	IPv4     []string `json:"ipv4,omitempty"`
	IPv6     []string `json:"ipv6,omitempty"`
	// DefaultRouteV4 is the observed default gateway and its
	// egress device ("gateway via device"), empty when the
	// host has no IPv4 default route through this link.
	DefaultRouteV4 string `json:"defaultRouteV4,omitempty"`
	// Unsupported marks build targets where the collector
	// cannot observe honestly (e.g. non-linux).
	Unsupported string `json:"unsupported,omitempty"`
	// ObservedAt is RFC3339.
	ObservedAt string `json:"observedAt"`
}
