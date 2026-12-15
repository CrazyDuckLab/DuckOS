package network

import (
	"strings"
	"testing"
)

// Corrected contract (outputs/codex-handoff-da7dbeb-reaccept
// independent_tunnel_policy_test.go, both FAILs — supersedes the
// earlier grant-before-drop reading of outputs/codex-handoff-f94ed28
// REPORT finding 2, including its note that an operator deny inside
// the pair must be expressed with a subsequent ct state new match:
// the operator drop now genuinely precedes the grant, so a plain
// drop keeps effect over NEW connections without any ct-state
// workaround). The declared networks form the named set tunnel_nets
// and ONE forward grant matches it on BOTH sides. Pinned here:
//  1. the declared exchange is granted by the set-scoped rule, never
//     by unilateral per-address accepts;
//  2. an operator DROP rule for a specific flow stands BEFORE the
//     tunnel grant, so a NEW connection matching the drop is dropped
//     even inside the declared exchange;
//  3. a foreign network gains nothing (no rule mentions it, and the
//     grant requires both addresses inside the declared set);
//  4. no direction is implicitly granted for undeclared networks;
//  5. established/related accepts precede everything operator-visible
//     (existing exchanges keep flowing through policy edits).
func TestTunnelledPolicyContract(t *testing.T) {
	cfg := minimalValidConfig(t)
	cfg.Firewall.TunnelledNetworks = []string{"10.77.0.0/24", "10.88.0.0/24"}
	cfg.Firewall.Rules = []Rule{{
		ID: "drop-guests-web", From: "eth2", To: "eth2",
		Protocol: "tcp", DestinationPort: 443, Action: "drop",
	}}
	plan, err := Render(cfg)
	if err != nil {
		t.Fatal(err)
	}
	chain := forwardChain(plan.NFTables)

	// 1. The declared exchange: the set-scoped grant, and no
	// unilateral per-address accepts.
	if !strings.Contains(chain, "ip saddr @tunnel_nets ip daddr @tunnel_nets counter accept") {
		t.Fatalf("the declared exchange is not granted by the set rule:\n%s", chain)
	}
	for _, unilateral := range []string{
		"ip saddr 10.77.0.0/24 counter accept",
		"ip daddr 10.77.0.0/24 counter accept",
		"ip saddr 10.88.0.0/24 counter accept",
		"ip daddr 10.88.0.0/24 counter accept",
	} {
		if strings.Contains(chain, unilateral) {
			t.Fatalf("unilateral per-address accept returned (%s):\n%s", unilateral, chain)
		}
	}
	// 2. The operator's drop rule is rendered verbatim and stands
	// BEFORE the tunnel grant: a NEW connection it matches is dropped
	// even inside the declared exchange.
	drop := `iifname "eth2" oifname "eth2" meta l4proto tcp tcp dport 443 counter drop`
	if !strings.Contains(chain, drop) {
		t.Fatalf("the operator drop rule is lost:\n%s", chain)
	}
	grantIdx := strings.Index(chain, "ip saddr @tunnel_nets ip daddr @tunnel_nets counter accept")
	dropIdx := strings.Index(chain, drop)
	if grantIdx < 0 || dropIdx < 0 || grantIdx < dropIdx {
		t.Fatalf("operator drop must precede the tunnel grant (grant=%d drop=%d):\n%s", grantIdx, dropIdx, chain)
	}
	// 3. A foreign network gains nothing.
	if strings.Contains(chain, "203.0.113.") {
		t.Fatalf("a foreign network appeared in the forward chain:\n%s", chain)
	}
	// 5. established/related precedes the operator rules.
	estIdx := strings.Index(chain, "ct state established,related accept")
	if estIdx < 0 || estIdx > dropIdx {
		t.Fatalf("established/related must precede operator rules (est=%d drop=%d)", estIdx, dropIdx)
	}
}

// Nested declarations collapse to the maximal prefix: the interval
// set refuses overlapping elements, and the broadest declared grant
// already covers the nested one — a saved config that declares both
// keeps rendering with a defined (widest declared) scope.
func TestTunnelledNetworksCollapseNestedPrefixes(t *testing.T) {
	cfg := minimalValidConfig(t)
	cfg.Firewall.TunnelledNetworks = []string{"10.77.0.0/24", "10.0.0.0/8", "10.88.0.0/24"}
	plan, err := Render(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(plan.NFTables, "elements = { 10.0.0.0/8 }") {
		t.Fatalf("nested prefixes did not collapse to the maximal one:\n%s", plan.NFTables)
	}
}

// Management boundaries are untouched by the tunnel grant: the input
// chain still refuses management-side noise, and the tunnel grants
// never appear in it.
func TestTunnelledGrantDoesNotLeakToInput(t *testing.T) {
	cfg := minimalValidConfig(t)
	cfg.Firewall.TunnelledNetworks = []string{"10.77.0.0/24"}
	out, err := Render(cfg)
	if err != nil {
		t.Fatal(err)
	}
	input := out.NFTables[:strings.Index(out.NFTables, "chain forward")]
	if strings.Contains(input, "ip saddr 10.77.0.0/24") {
		t.Fatalf("the tunnel grant leaked into the input chain:\n%s", input)
	}
}

// Family contract (outputs/codex-handoff-bdfbf9a-reaccept
// independent_tunnel_family_test.go): the model admits IPv6 tunnelled
// networks, and each family renders its OWN named set with its own
// both-sides grant — never an IPv6 prefix inside the ipv4_addr set.
func TestTunnelledNetworksRenderPerFamily(t *testing.T) {
	cfg := minimalValidConfig(t)
	cfg.Firewall.TunnelledNetworks = []string{"10.77.0.0/24", "fd77::/64", "fd88::/64"}
	plan, err := Render(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(plan.NFTables, "set tunnel_nets") ||
		!strings.Contains(plan.NFTables, "elements = { 10.77.0.0/24 }") ||
		!strings.Contains(plan.NFTables, "type ipv4_addr") {
		t.Fatalf("the IPv4 family set is lost:\n%s", plan.NFTables)
	}
	if !strings.Contains(plan.NFTables, "set tunnel_nets6") ||
		!strings.Contains(plan.NFTables, "type ipv6_addr") ||
		!strings.Contains(plan.NFTables, "elements = { fd77::/64, fd88::/64 }") {
		t.Fatalf("the IPv6 family set is lost:\n%s", plan.NFTables)
	}
	chain := forwardChain(plan.NFTables)
	if !strings.Contains(chain, "ip saddr @tunnel_nets ip daddr @tunnel_nets counter accept") {
		t.Fatalf("the IPv4 grant is lost:\n%s", chain)
	}
	if !strings.Contains(chain, "ip6 saddr @tunnel_nets6 ip6 daddr @tunnel_nets6 counter accept") {
		t.Fatalf("the IPv6 grant is lost:\n%s", chain)
	}
	// Family matches must pair with their family's keys: no ip6 match
	// against the IPv4 set and vice versa.
	if strings.Contains(chain, "ip saddr @tunnel_nets6") || strings.Contains(chain, "ip6 saddr @tunnel_nets ") {
		t.Fatalf("family keys crossed between sets:\n%s", chain)
	}
}

// The operator-drop precedence holds per family: the v6 grant stands
// AFTER an operator drop targeting the v6 exchange.
func TestTunnelledIPv6GrantRespectsOperatorDrop(t *testing.T) {
	cfg := minimalValidConfig(t)
	cfg.Firewall.TunnelledNetworks = []string{"fd77::/64", "fd88::/64"}
	cfg.Firewall.Rules = []Rule{{
		ID: "drop-v6-web", From: "eth2", To: "eth2",
		Protocol: "tcp", DestinationPort: 443, Action: "drop",
	}}
	plan, err := Render(cfg)
	if err != nil {
		t.Fatal(err)
	}
	chain := forwardChain(plan.NFTables)
	dropIdx := strings.Index(chain, "tcp dport 443 counter drop")
	grantIdx := strings.Index(chain, "ip6 saddr @tunnel_nets6 ip6 daddr @tunnel_nets6 counter accept")
	if dropIdx < 0 || grantIdx < 0 || grantIdx < dropIdx {
		t.Fatalf("operator drop must precede the IPv6 grant (drop=%d grant=%d):\n%s", dropIdx, grantIdx, chain)
	}
	if strings.Contains(plan.NFTables, "type ipv4_addr") && strings.Contains(plan.NFTables, "fd77::/64") {
		t.Fatalf("IPv6 prefixes placed into an IPv4 set:\n%s", plan.NFTables)
	}
}

// Whole-address-space v6 declarations stay refused, host bits too.
func TestValidateTunnelledNetworksIPv6Refusals(t *testing.T) {
	base := minimalValidConfig(t)
	bad := []struct {
		nets []string
		want string
	}{
		{[]string{"::/0"}, "whole address space"},
		{[]string{"fd77::1/64"}, "host bits"},
		{[]string{"fd77::/64", "fd77::/64"}, "duplicate"},
	}
	for _, tc := range bad {
		cfg := base
		cfg.Firewall.TunnelledNetworks = tc.nets
		err := cfg.Validate()
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("Validate(%v) = %v, want %s", tc.nets, err, tc.want)
		}
	}
	// The supported model input: a validated v6 pair renders without
	// an IPv4 set.
	cfg := base
	cfg.Firewall.TunnelledNetworks = []string{"fd77::/64", "fd88::/64"}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("validated v6 input refused: %v", err)
	}
	plan, err := Render(cfg)
	if err != nil {
		t.Fatalf("validated v6 input failed rendering: %v", err)
	}
	if strings.Contains(plan.NFTables, "type ipv4_addr") {
		t.Fatalf("v6-only declaration produced an IPv4 set:\n%s", plan.NFTables)
	}
}
