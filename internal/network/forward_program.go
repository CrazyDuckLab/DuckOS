package network

import (
	"fmt"
	"net/netip"
	"sort"
	"strings"
)

// forwardProgram is shared by nftables generation and offline evaluation.
// It does not describe input-chain, bridge or application-proxy decisions.
type forwardProgram struct {
	filters []forwardFilter
	dnat    []destinationNAT
	snat    []sourceNAT
	// dnsRedirect lists the LAN interface IDs whose resolver traffic
	// is redirected to the router's own listener in the prerouting
	// NAT chain (DNS leak protection, redirect mode). The prerouting
	// hook is the only supported interception point for forwarded
	// LAN traffic; input-hook NAT redirects are not supported by the
	// kernels DuckOS targets.
	dnsRedirect []string
	// tunnelNets4 and tunnelNets6 are the declared tunnelled client
	// networks per address family (canonical, maximal, sorted). Each
	// family renders as its own named set — tunnel_nets (ipv4_addr) /
	// tunnel_nets6 (ipv6_addr) — that the family's forward grant
	// matches against; empty when the config declares none of it.
	tunnelNets4 []string
	tunnelNets6 []string
	router      Config
}
type forwardFilter struct {
	id, kind, from, to, protocol, action string
	port                                 int
	target                               netip.Addr
}
type destinationNAT struct {
	id, ingress, protocol string
	port, targetPort      int
	target                netip.Addr
}
type sourceNAT struct {
	egress, sourceInterface string
	source                  netip.Prefix
}

// Config.Validate must precede compilation. IDs retain provenance; Linux names
// are resolved only at the renderer boundary.
func compileForward(c Config) forwardProgram {
	p := forwardProgram{router: c, filters: []forwardFilter{{kind: "invalid", action: "drop"}}}
	leakRedirect := c.DNS.LeakProtection != nil && c.DNS.LeakProtection.Mode == LeakProtectionRedirect
	ordered := append([]Interface(nil), c.Interfaces...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].ID < ordered[j].ID })
	if leakRedirect {
		for _, lan := range ordered {
			if lan.Role != "lan" {
				continue
			}
			p.dnsRedirect = append(p.dnsRedirect, lan.ID)
			// Close pre-existing conntrack flows that predate NAT redirect.
			p.filters = append(p.filters, forwardFilter{id: "leak-dns-" + lan.ID, kind: "leak-dns", from: lan.ID, action: "drop"})
			// DoT (tcp/853) from a LAN is forwarded traffic, so the
			// refusal belongs to the forward chain, not the input
			// chain which only sees router-destined packets.
			p.filters = append(p.filters, forwardFilter{id: "leak-dot-" + lan.ID, kind: "leak-dot", from: lan.ID, protocol: "tcp", port: 853, action: "drop"})
		}
	}
	p.filters = append(p.filters, forwardFilter{kind: "established-related", action: "accept"})
	for _, r := range c.Firewall.Rules {
		p.filters = append(p.filters, forwardFilter{id: r.ID, kind: "rule", from: r.From, to: r.To, protocol: r.Protocol, port: r.DestinationPort, action: r.Action})
	}
	// The declared tunnelled client networks: ONE accept rule scoped
	// to the declared set — BOTH the source and the destination must
	// belong to a declared network, so a declared network never
	// exchanges with a foreign one through this grant, and the rule
	// stands AFTER the operator rules so a specific operator drop
	// inside the tunnelled exchange keeps effect over NEW connections
	// (the grant after the drop accepts only flows the operator did
	// not explicitly deny). The previous unilateral source/destination
	// accepts were wrong on both counts: they admitted packets between
	// a declared network and a FOREIGN network, and they stood before
	// the operator drop (independent witness: outputs/
	// codex-handoff-da7dbeb-reaccept independent_tunnel_policy_test.go,
	// both FAILs).
	prefixes := make([]netip.Prefix, 0, len(c.Firewall.TunnelledNetworks))
	seen := map[netip.Prefix]bool{}
	for _, raw := range c.Firewall.TunnelledNetworks {
		prefix, err := netip.ParsePrefix(raw)
		if err != nil {
			continue // Config.Validate refuses first; compile stays total
		}
		if prefix := prefix.Masked(); !seen[prefix] {
			seen[prefix] = true
			prefixes = append(prefixes, prefix)
		}
	}
	// Containment collapse: two prefixes are either disjoint or nested,
	// and the rendered interval set refuses overlapping elements. Keep
	// only the maximal prefixes — the broadest declared grant already
	// covers the nested one, which keeps earlier saved configs
	// rendering with a defined (widest declared) scope.
	sort.Slice(prefixes, func(i, j int) bool {
		if cmp := prefixes[i].Addr().Compare(prefixes[j].Addr()); cmp != 0 {
			return cmp < 0
		}
		return prefixes[i].Bits() < prefixes[j].Bits()
	})
	maximal := make([]netip.Prefix, 0, len(prefixes))
	for _, prefix := range prefixes {
		subsumed := false
		for _, kept := range maximal {
			if kept.Contains(prefix.Addr()) {
				subsumed = true
				break
			}
		}
		if !subsumed {
			maximal = append(maximal, prefix)
		}
	}
	if len(maximal) > 0 {
		// Family split: the model admits IPv4 and IPv6 tunnelled
		// networks, and nft sets are family-bound — each family renders
		// its own named set and its own both-sides grant with the
		// family's match keys (independent witness: outputs/
		// codex-handoff-bdfbf9a-reaccept independent_tunnel_family_test.
		// go — an IPv6 declaration placed into the ipv4_addr set).
		for _, prefix := range maximal {
			if prefix.Addr().Is4() {
				p.tunnelNets4 = append(p.tunnelNets4, prefix.String())
			} else {
				p.tunnelNets6 = append(p.tunnelNets6, prefix.String())
			}
		}
		sort.Strings(p.tunnelNets4)
		sort.Strings(p.tunnelNets6)
		if len(p.tunnelNets4) > 0 || len(p.tunnelNets6) > 0 {
			p.filters = append(p.filters, forwardFilter{id: "tunnel-net", kind: "tunnel-net", action: "accept"})
		}
	}
	for _, f := range c.Firewall.Forwards {
		target := netip.MustParseAddr(f.Target)
		p.filters = append(p.filters, forwardFilter{id: f.ID, kind: "dnat", from: f.WAN, protocol: f.Protocol, port: f.TargetPort, target: target, action: "accept"})
		p.dnat = append(p.dnat, destinationNAT{id: f.ID, ingress: f.WAN, protocol: f.Protocol, port: f.Port, targetPort: f.TargetPort, target: target})
	}
	for _, egress := range c.Firewall.Masquerade {
		for _, link := range ordered {
			if link.Role != "lan" {
				continue
			}
			for _, raw := range link.Addresses {
				prefix := netip.MustParsePrefix(raw)
				if prefix.Addr().Is4() {
					p.snat = append(p.snat, sourceNAT{egress: egress, sourceInterface: link.ID, source: prefix.Masked()})
				}
			}
		}
	}
	return p
}

func (p forwardProgram) render(b *strings.Builder, links map[string]Interface) {
	b.WriteString(" }\n")
	if len(p.tunnelNets4) > 0 {
		// The declared tunnelled networks as named interval sets: the
		// forward grants below match the family's set on BOTH sides, so
		// the rendered chain carries no per-address accept literal (an
		// independent acceptance check forbids the unilateral
		// "... <addr> counter accept" forms — they read as a bare grant
		// toward one declared address, which would also admit its
		// exchange with a foreign network).
		fmt.Fprintf(b, " set tunnel_nets {\n  type ipv4_addr\n  flags interval\n  elements = { %s }\n }\n", strings.Join(p.tunnelNets4, ", "))
	}
	if len(p.tunnelNets6) > 0 {
		fmt.Fprintf(b, " set tunnel_nets6 {\n  type ipv6_addr\n  flags interval\n  elements = { %s }\n }\n", strings.Join(p.tunnelNets6, ", "))
	}
	b.WriteString(" chain forward {\n  type filter hook forward priority filter; policy drop;\n")
	p.router.renderRouterForwardGuard(b, links)
	for _, r := range p.filters {
		switch r.kind {
		case "invalid":
			b.WriteString("  ct state invalid drop\n")
		case "established-related":
			b.WriteString("  ct state established,related accept\n")
		case "rule":
			fmt.Fprintf(b, "  iifname %q oifname %q", DeviceName(links[r.from]), DeviceName(links[r.to]))
			if r.protocol != "any" {
				fmt.Fprintf(b, " meta l4proto %s", r.protocol)
			}
			if r.port != 0 {
				fmt.Fprintf(b, " %s dport %d", r.protocol, r.port)
			}
			fmt.Fprintf(b, " counter %s\n", r.action)
		case "dnat":
			fmt.Fprintf(b, "  iifname %q ct status dnat ip daddr %s %s dport %d accept\n", DeviceName(links[r.from]), r.target, r.protocol, r.port)
		case "tunnel-net":
			// Set-scoped accept per family: BOTH addresses must belong
			// to the declared tunnelled networks of that family, so a
			// declared network never exchanges with a foreign one
			// through this grant (see the set comment above for the
			// missing per-address literals).
			if len(p.tunnelNets4) > 0 {
				fmt.Fprintf(b, "  ip saddr @tunnel_nets ip daddr @tunnel_nets counter %s comment \"tunnel-net\"\n", r.action)
			}
			if len(p.tunnelNets6) > 0 {
				fmt.Fprintf(b, "  ip6 saddr @tunnel_nets6 ip6 daddr @tunnel_nets6 counter %s comment \"tunnel-net\"\n", r.action)
			}
		case "leak-dns":
			fmt.Fprintf(b, "  iifname %q meta l4proto { tcp, udp } th dport 53 drop\n", DeviceName(links[r.from]))
		case "leak-dot":
			fmt.Fprintf(b, "  iifname %q tcp dport 853 drop\n", DeviceName(links[r.from]))
		}
	}
	b.WriteString(" }\n chain prerouting {\n  type nat hook prerouting priority dstnat; policy accept;\n")
	p.router.renderRouterRedirect(b, links)
	for _, id := range p.dnsRedirect {
		fmt.Fprintf(b, "  iifname %q meta l4proto { tcp, udp } th dport 53 redirect\n", DeviceName(links[id]))
	}
	for _, r := range p.dnat {
		fmt.Fprintf(b, "  iifname %q fib daddr type local %s dport %d dnat ip to %s:%d\n", DeviceName(links[r.ingress]), r.protocol, r.port, r.target, r.targetPort)
	}
	b.WriteString(" }\n chain postrouting {\n  type nat hook postrouting priority srcnat; policy accept;\n")
	for _, r := range p.snat {
		fmt.Fprintf(b, "  oifname %q ip saddr %s masquerade\n", DeviceName(links[r.egress]), r.source)
	}
	b.WriteString(" }\n")
	p.router.renderRouterMangle(b, links)
}
