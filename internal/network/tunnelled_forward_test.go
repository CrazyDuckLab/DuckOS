package network

import (
	"strings"
	"testing"
)

// The lab's client forwarding must live IN the committed config: the
// hand-inserted nft rules died on every Safe Apply because the duckos
// table is product-owned (independent witness: outputs/
// codex-handoff-22a35fe REPORT finding 7 — the DNS Apply wiped the
// client forwarding and the stands needed hand repair). The declared
// networks render as the named interval set tunnel_nets and ONE
// forward grant matching the set on BOTH sides (corrected contract:
// outputs/codex-handoff-da7dbeb-reaccept
// independent_tunnel_policy_test.go), re-rendered on every apply.
func TestRenderTunnelledNetworksForwardAccepts(t *testing.T) {
	cfg := minimalValidConfig(t)
	cfg.Firewall.TunnelledNetworks = []string{"10.77.0.0/24", "10.88.0.0/24"}
	plan, err := Render(cfg)
	if err != nil {
		t.Fatal(err)
	}
	out := plan.NFTables
	if !strings.Contains(out, "set tunnel_nets") ||
		!strings.Contains(out, "elements = { 10.77.0.0/24, 10.88.0.0/24 }") {
		t.Fatalf("render lost the tunnel_nets set:\n%s", out)
	}
	if !strings.Contains(forwardChain(out), "ip saddr @tunnel_nets ip daddr @tunnel_nets counter accept") {
		t.Fatalf("render lost the set-scoped tunnel grant:\n%s", forwardChain(out))
	}
	// No unilateral per-address accepts: each would read as a grant
	// toward one declared network, which also admits its exchange
	// with a foreign network.
	for _, unilateral := range []string{
		"ip saddr 10.77.0.0/24 counter accept",
		"ip daddr 10.77.0.0/24 counter accept",
		"ip saddr 10.88.0.0/24 counter accept",
		"ip daddr 10.88.0.0/24 counter accept",
	} {
		if strings.Contains(out, unilateral) {
			t.Fatalf("unilateral per-address accept returned (%s):\n%s", unilateral, forwardChain(out))
		}
	}
}

// A config WITHOUT the field renders no tunnel accepts: the previous
// behavior of other stands is untouched.
func TestRenderWithoutTunnelledNetworksHasNoAccepts(t *testing.T) {
	cfg := minimalValidConfig(t)
	plan, err := Render(cfg)
	if err != nil {
		t.Fatal(err)
	}
	out := plan.NFTables
	if strings.Contains(out, "tunnel_nets") {
		t.Fatal("render invented tunnel accepts without the declaration")
	}
}

// The DNS-editor commit path re-renders the same chain: a Safe Apply
// whose delta is a DNS record keeps the tunnel grant (the regression
// the REPORT finding describes).
func TestDNSDeltaKeepsTunnelledAccepts(t *testing.T) {
	base := minimalValidConfig(t)
	base.Firewall.TunnelledNetworks = []string{"10.77.0.0/24", "10.88.0.0/24"}
	next := base
	next.DNS.Records = append(append([]Record(nil), base.DNS.Records...), Record{Name: "night.lan", Address: "192.0.2.30"})
	plan, err := Render(next)
	if err != nil {
		t.Fatal(err)
	}
	out := plan.NFTables
	if !strings.Contains(forwardChain(out), "ip saddr @tunnel_nets ip daddr @tunnel_nets counter accept") {
		t.Fatal("the DNS delta wiped the tunnelled grant")
	}
}

func TestValidateTunnelledNetworksRefusals(t *testing.T) {
	base := minimalValidConfig(t)
	bad := []struct {
		nets []string
		want string
	}{
		{[]string{"10.77.0.5/24"}, "host bits"},
		{[]string{"not-a-prefix"}, "canonical prefix"},
		{[]string{"0.0.0.0/0"}, "whole address space"},
		{[]string{"10.77.0.0/24", "10.77.0.0/24"}, "duplicate"},
	}
	for _, tc := range bad {
		cfg := base
		cfg.Firewall.TunnelledNetworks = tc.nets
		err := cfg.Validate()
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("Validate(%v) = %v, want %s", tc.nets, err, tc.want)
		}
	}
}

func forwardChain(render string) string {
	i := strings.Index(render, "chain forward {")
	if i < 0 {
		return ""
	}
	return render[i:]
}

func minimalValidConfig(t *testing.T) Config {
	t.Helper()
	cfg := Config{
		Version: 1,
		Interfaces: []Interface{
			{ID: "eth1", Name: "eth1", Kind: "physical", Role: "lan", Management: true, MTU: 1500, DHCPClient: "none", Addresses: []string{"198.51.100.21/24"}},
			{ID: "eth2", Name: "eth2", Kind: "physical", Role: "lan", MTU: 1500, DHCPClient: "none", Addresses: []string{"198.51.200.21/24"}},
		},
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("fixture invalid: %v", err)
	}
	return cfg
}
