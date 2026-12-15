package network

import (
	"strings"
	"testing"
)

func TestIndependentTunnelSetAcceptsValidatedIPv6(t *testing.T) {
	cfg := minimalValidConfig(t)
	cfg.Firewall.TunnelledNetworks = []string{"fd77::/64", "fd88::/64"}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("supported model input rejected: %v", err)
	}
	plan, err := Render(cfg)
	if err != nil {
		t.Fatalf("validated input failed rendering: %v", err)
	}
	if strings.Contains(plan.NFTables, "fd77::/64") && strings.Contains(plan.NFTables, "type ipv4_addr") && !strings.Contains(plan.NFTables, "type ipv6_addr") {
		t.Fatalf("validated IPv6 prefixes placed into IPv4-only set\n%s", plan.NFTables)
	}
}
func TestIndependentNamedTunnelGrantRespectsDeny(t *testing.T) {
	cfg := minimalValidConfig(t)
	cfg.Firewall.TunnelledNetworks = []string{"10.77.0.0/24", "10.88.0.0/24"}
	cfg.Firewall.Rules = []Rule{{ID: "deny-web", From: "eth2", To: "eth2", Protocol: "tcp", DestinationPort: 443, Action: "drop"}}
	plan, err := Render(cfg)
	if err != nil {
		t.Fatal(err)
	}
	chain := forwardChain(plan.NFTables)
	grant := strings.Index(chain, "ip saddr @tunnel_nets ip daddr @tunnel_nets counter accept")
	drop := strings.Index(chain, "tcp dport 443 counter drop")
	if grant < 0 || drop < 0 || drop > grant {
		t.Fatalf("expected actual both-sides grant after operator drop\n%s", chain)
	}
}
