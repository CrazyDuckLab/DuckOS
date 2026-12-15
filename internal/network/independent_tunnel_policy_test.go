package network

import (
	"strings"
	"testing"
)

func TestIndependentTunnelExchangeConstrainedToDeclaredNetworks(t *testing.T) {
	cfg := minimalValidConfig(t)
	cfg.Firewall.TunnelledNetworks = []string{"10.77.0.0/24", "10.88.0.0/24"}
	plan, err := Render(cfg)
	if err != nil {
		t.Fatal(err)
	}
	chain := forwardChain(plan.NFTables)
	for _, unilateral := range []string{"ip saddr 10.77.0.0/24 counter accept", "ip daddr 10.88.0.0/24 counter accept"} {
		if strings.Contains(chain, unilateral) {
			t.Fatalf("unilateral grant also accepts a packet between a declared network and foreign network 203.0.113.0/24: %s\n%s", unilateral, chain)
		}
	}
}
func TestIndependentOperatorDropPrecedesTunnelGrant(t *testing.T) {
	cfg := minimalValidConfig(t)
	cfg.Firewall.TunnelledNetworks = []string{"10.77.0.0/24", "10.88.0.0/24"}
	cfg.Firewall.Rules = []Rule{{ID: "deny-web", From: "eth2", To: "eth2", Protocol: "tcp", DestinationPort: 443, Action: "drop"}}
	plan, err := Render(cfg)
	if err != nil {
		t.Fatal(err)
	}
	chain := forwardChain(plan.NFTables)
	grant := strings.Index(chain, "ip saddr 10.77.0.0/24 counter accept")
	drop := strings.Index(chain, "tcp dport 443 counter drop")
	if drop < 0 {
		t.Fatal("expected operator drop missing")
	}
	if grant >= 0 && grant < drop {
		t.Fatalf("declared-source NEW TCP/443 packet is accepted before its matching operator drop\n%s", chain)
	}
}
