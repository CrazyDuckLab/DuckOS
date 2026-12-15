// dhcpsnoop/enforce.go: enforceable DHCP snooping and Dynamic ARP
// Inspection on Linux bridges through the scoped nft launcher.
//
// Enforcement model (bridge family, table duckos_snoop):
//   - Untrusted bridge ports may never originate DHCP server traffic
//     (UDP dport 67): a rogue DHCP server on a LAN port is dropped.
//   - ARP on untrusted ports is validated against the legitimate
//     binding table (the router's own dnsmasq leases): ARP sender
//     (ip . mac) pairs outside the table are refused, spoofed ARP
//     replies cannot poison neighbours. Gratuitous probes (sender ip
//     0.0.0.0) pass so duplicate-address detection keeps working.
//   - Trusted ports (uplinks, known trunks) are never filtered.
//
// The binding table comes from the authoritative local DHCP server
// (dnsmasq lease file): the router itself assigns the leases, so the
// table is real, refreshes with the lease file, and expires with the
// lease lifetime. A port that cannot support the enforcement is
// refused with a precise capability error (nft --check preflight); the
// manager never claims enforcement from a read-only model.
package dhcpsnoop

import (
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"sort"
	"strings"
)

// SnoopPort is one bridge port in the enforcement plan.
type SnoopPort struct {
	Name    string `json:"name"`
	Trusted bool   `json:"trusted"`
}

// EnforcementConfig is the desired snooping/DAI state.
type EnforcementConfig struct {
	SchemaVersion int         `json:"schemaVersion"`
	Enabled       bool        `json:"enabled"`
	Bridge        string      `json:"bridge,omitempty"`
	Ports         []SnoopPort `json:"ports,omitempty"`
	// LeaseFile is the authoritative binding source (dnsmasq lease
	// file); bindings refresh on every sync.
	LeaseFile string `json:"leaseFile,omitempty"`
}

var snoopPortPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,14}$`)

// Canonical checks the config shape.
func (c EnforcementConfig) Canonical() error {
	if c.SchemaVersion != 1 {
		return errors.New("dhcpsnoop: unsupported schemaVersion")
	}
	if !c.Enabled {
		return nil
	}
	if c.Bridge == "" || !snoopPortPattern.MatchString(c.Bridge) {
		return errors.New("dhcpsnoop: bridge name is required and canonical")
	}
	if c.LeaseFile == "" || !strings.HasPrefix(c.LeaseFile, "/") || strings.Contains(c.LeaseFile, "..") {
		return errors.New("dhcpsnoop: lease file must be an absolute canonical path")
	}
	if len(c.Ports) == 0 {
		return errors.New("dhcpsnoop: at least one port is required when enabled")
	}
	seen := map[string]bool{}
	for _, p := range c.Ports {
		if !snoopPortPattern.MatchString(p.Name) {
			return fmt.Errorf("dhcpsnoop: port name %q is not canonical", p.Name)
		}
		if seen[p.Name] {
			return fmt.Errorf("dhcpsnoop: duplicate port %s", p.Name)
		}
		seen[p.Name] = true
	}
	return nil
}

// ValidateRefusesMgmt is the anti-lockout gate: the management ports
// (and the ports of the management bridge) may never be marked
// untrusted — a snooping policy that blackholes the operator's own
// link is refused before it reaches the kernel.
func (c EnforcementConfig) ValidateRefusesMgmt(mgmtPorts []string) error {
	bad := map[string]bool{}
	for _, m := range mgmtPorts {
		bad[m] = true
	}
	for _, p := range c.Ports {
		if !p.Trusted && bad[p.Name] {
			return fmt.Errorf("dhcpsnoop: port %s carries management traffic and cannot be untrusted", p.Name)
		}
	}
	return nil
}

// Binding is one legitimate (ip . mac) pair.
type Binding struct {
	IP  netip.Addr
	MAC string
}

// RenderBatch renders the full atomic nft batch for the config and
// current bindings. Bindings are inline composite sets on each
// untrusted port's DAI rule; a lease refresh re-renders the batch (the
// destroy+recreate idiom keeps every apply atomic).
func RenderBatch(cfg EnforcementConfig, bindings []Binding) ([]byte, error) {
	if err := cfg.Canonical(); err != nil {
		return nil, err
	}
	var b strings.Builder
	if !cfg.Enabled {
		b.WriteString("destroy table bridge duckos_snoop\n")
		return []byte(b.String()), nil
	}
	// Deduplicate and normalise bindings.
	seen := map[string]Binding{}
	for _, bind := range bindings {
		if !bind.IP.IsValid() || bind.MAC == "" {
			continue
		}
		key := bind.IP.String() + "|" + strings.ToLower(bind.MAC)
		seen[key] = Binding{IP: bind.IP, MAC: strings.ToLower(bind.MAC)}
	}
	ordered := make([]Binding, 0, len(seen))
	for _, bind := range seen {
		ordered = append(ordered, bind)
	}
	sort.Slice(ordered, func(i, k int) bool {
		if ordered[i].IP.String() != ordered[k].IP.String() {
			return ordered[i].IP.String() < ordered[k].IP.String()
		}
		return ordered[i].MAC < ordered[k].MAC
	})

	b.WriteString("destroy table bridge duckos_snoop\n")
	b.WriteString("table bridge duckos_snoop {\n")
	for _, p := range cfg.Ports {
		if p.Trusted {
			continue
		}
		fmt.Fprintf(&b, "\tchain ingress_%s {\n", portChainSuffix(p.Name))
		fmt.Fprintf(&b, "\t\ttype filter hook input priority -500; policy accept; device \"%s\";\n", p.Name)
		// DHCP snooping: server messages never originate on untrusted ports.
		fmt.Fprintf(&b, "\t\tudp dport 67 counter drop\n")
		// DAI: sender (ip . mac) must be a legitimate binding; probes
		// (sender ip 0.0.0.0) pass.
		if len(ordered) == 0 {
			fmt.Fprintf(&b, "\t\tarp saddr ip 0.0.0.0 counter accept\n")
			fmt.Fprintf(&b, "\t\tarp saddr ip . ether saddr counter drop\n")
		} else {
			fmt.Fprintf(&b, "\t\tarp saddr ip 0.0.0.0 counter accept\n")
			fmt.Fprintf(&b, "\t\tarp saddr ip . ether saddr != { %s } counter drop\n", bindingSetItems(ordered))
		}
		b.WriteString("\t}\n")
	}
	b.WriteString("}\n")
	return []byte(b.String()), nil
}

func portChainSuffix(port string) string {
	out := make([]rune, 0, len(port))
	for _, r := range port {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			out = append(out, r)
		default:
			out = append(out, 'x')
		}
	}
	return string(out)
}

func bindingSetItems(ordered []Binding) string {
	items := make([]string, 0, len(ordered))
	for _, bind := range ordered {
		items = append(items, bind.IP.String()+" . "+bind.MAC)
	}
	return strings.Join(items, ", ")
}

// Counters is the bounded readback of the enforcement table.
type Counters struct {
	Enabled      bool              `json:"enabled"`
	Bridge       string            `json:"bridge,omitempty"`
	Untrusted    []string          `json:"untrustedPorts,omitempty"`
	BindingCount int               `json:"bindingCount"`
	Drops        map[string]uint64 `json:"drops,omitempty"`
	Ruleset      string            `json:"ruleset,omitempty"`
}
