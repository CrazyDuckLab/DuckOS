package network

import (
	"errors"
	"fmt"
	"net/netip"
	"sort"
	"strings"

	"github.com/CrazyDuckLab/DuckOS/internal/xray"
)

func (c Config) validateXrayRouting() error {
	if err := c.XrayRouting.Validate(); err != nil {
		return err
	}
	if c.XrayRouting == nil {
		return nil
	}
	if c.DNS.LeakProtection == nil || c.DNS.LeakProtection.Mode != LeakProtectionRedirect {
		return errors.New("router proxy requires DNS leak protection redirect")
	}
	links := map[string]Interface{}
	for _, i := range c.Interfaces {
		links[i.ID] = i
	}
	for _, client := range c.XrayRouting.Clients {
		link, ok := links[client.InterfaceID]
		if !ok || link.Role != "lan" {
			return errors.New("router proxy client must bind a configured LAN")
		}
		for _, raw := range client.Sources {
			source, _ := netip.ParsePrefix(raw)
			within := false
			for _, address := range link.Addresses {
				lan, err := netip.ParsePrefix(address)
				if err == nil && lan.Bits() <= source.Bits() && lan.Contains(source.Addr()) {
					within = true
				}
			}
			if !within {
				return errors.New("router proxy client selector must lie inside its LAN prefix")
			}
		}
	}
	return nil
}
func (c Config) routerBindings() []xray.RouterBinding {
	if c.XrayRouting == nil {
		return nil
	}
	bindings, _ := c.XrayRouting.Bindings()
	return bindings
}
func routerSource(binding xray.RouterBinding, raw string, links map[string]Interface) string {
	family := "ip"
	if netip.MustParsePrefix(raw).Addr().Is6() {
		family = "ip6"
	}
	return fmt.Sprintf("iifname %q %s saddr %s", DeviceName(links[binding.InterfaceID]), family, raw)
}
func (c Config) routerLANs(links map[string]Interface) []string {
	seen := map[string]bool{}
	for _, b := range c.routerBindings() {
		seen[DeviceName(links[b.InterfaceID])] = true
	}
	names := make([]string, 0, len(seen))
	for n := range seen {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// Guard before established accepts: old conntrack entries must not preserve an
// unapproved DNS resolver or allow a pre-policy forwarding connection to leak.
func (c Config) renderRouterInputGuard(out *strings.Builder, links map[string]Interface) {
	for _, binding := range c.routerBindings() {
		for _, source := range binding.Sources {
			fmt.Fprintf(out, "  %s meta l4proto { tcp, udp } th dport { 53, 853 } drop\n", routerSource(binding, source, links))
		}
	}
	for _, lan := range c.routerLANs(links) {
		fmt.Fprintf(out, "  iifname %q meta nfproto ipv6 meta l4proto { tcp, udp } th dport { 53, 853 } drop\n", lan)
	}
}
func (c Config) renderRouterInput(out *strings.Builder, links map[string]Interface) {
	// TPROXY delivers marked general-UDP flows to the local dokodemo
	// listener through the input hook; without this accept the input
	// policy drop would blackhole the proxied data plane.
	if c.routerUDPProxyEnabled() {
		fmt.Fprintf(out, "  meta l4proto udp meta mark %d accept\n", tproxyFirewallMark)
	}
	for _, binding := range c.routerBindings() {
		for _, source := range binding.Sources {
			predicate := routerSource(binding, source, links)
			fmt.Fprintf(out, "  %s ct status dnat tcp dport { %d, %d } accept\n", predicate, binding.TCPPort, binding.DNSPort)
			fmt.Fprintf(out, "  %s ct status dnat udp dport %d accept\n", predicate, binding.DNSPort)
		}
	}
}

// tproxyFirewallMark is the fwmark the TPROXY chain stamps and the
// input chain admits. It must stay in sync with the scoped route
// launcher's fixed tproxy rules (routelaunch.TProxyMark).
const tproxyFirewallMark = 2

// routerUDPProxyEnabled reports whether any client selects the
// general UDP proxy data plane.
func (c Config) routerUDPProxyEnabled() bool {
	if c.XrayRouting == nil {
		return false
	}
	for _, client := range c.XrayRouting.Clients {
		if client.UDP == "proxy" {
			return true
		}
	}
	return false
}

// renderRouterMangle emits the TPROXY prerouting chain. It lives at
// mangle priority -150 so it runs before the NAT dstnat redirect and
// can transparently local-deliver general UDP flows; DNS stays
// excluded because the NAT redirect owns resolver policy.
func (c Config) renderRouterMangle(out *strings.Builder, links map[string]Interface) {
	if !c.routerUDPProxyEnabled() {
		// No mangle chain: the table closes after the NAT chains.
		out.WriteString("}\n")
		return
	}
	out.WriteString(" chain tproxy-prerouting {\n  type filter hook prerouting priority mangle - 150; policy accept;\n")
	for _, binding := range c.routerBindings() {
		if !binding.UDPProxy {
			continue
		}
		for _, source := range binding.Sources {
			predicate := routerSource(binding, source, links)
			// TPROXY is family-specific: the IPv6 selector must use
			// `tproxy ip6`, which requires the launcher-owned ip6
			// local-route pair (installed by tproxy-up together with
			// the IPv4 pair).
			if strings.Contains(predicate, "ip6 saddr") {
				fmt.Fprintf(out, "  %s meta l4proto udp th dport != 53 tproxy ip6 to :%d meta mark set %d\n", predicate, binding.UDPPort, tproxyFirewallMark)
				continue
			}
			fmt.Fprintf(out, "  %s meta l4proto udp th dport != 53 tproxy ip to :%d meta mark set %d\n", predicate, binding.UDPPort, tproxyFirewallMark)
		}
	}
	out.WriteString(" }\n}\n")
}
func (c Config) renderRouterForwardGuard(out *strings.Builder, links map[string]Interface) {
	for _, binding := range c.routerBindings() {
		for _, source := range binding.Sources {
			fmt.Fprintf(out, "  %s counter drop\n", routerSource(binding, source, links))
		}
	}
	// IP-based selection cannot infer the IPv6 identities of an IPv4-selected
	// device. Every IPv6 data flow on these LANs needs its own explicit policy.
	for _, lan := range c.routerLANs(links) {
		fmt.Fprintf(out, "  iifname %q meta nfproto ipv6 counter drop\n", lan)
	}
}
func (c Config) renderRouterRedirect(out *strings.Builder, links map[string]Interface) {
	for _, binding := range c.routerBindings() {
		for _, source := range binding.Sources {
			predicate := routerSource(binding, source, links)
			fmt.Fprintf(out, "  %s meta l4proto { tcp, udp } th dport 53 redirect to :%d\n", predicate, binding.DNSPort)
			// Preserve access to the router's own management/services. DNS above is
			// deliberately intercepted even when the client addresses this router.
			fmt.Fprintf(out, "  %s fib daddr type local return\n", predicate)
			fmt.Fprintf(out, "  %s meta l4proto tcp redirect to :%d\n", predicate, binding.TCPPort)
		}
	}
}
