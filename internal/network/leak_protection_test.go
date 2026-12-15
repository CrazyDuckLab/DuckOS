package network

import (
	"encoding/json"
	"strings"
	"testing"
)

func leakProtectionFixture(mode string) Config {
	c := fixture()
	if mode != "" {
		c.DNS.LeakProtection = &LeakProtection{Mode: mode}
	}
	return c
}

func TestLeakProtectionValidation(t *testing.T) {
	if err := leakProtectionFixture(LeakProtectionRedirect).Validate(); err != nil {
		t.Fatalf("redirect on a managed LAN must validate: %v", err)
	}
	if err := leakProtectionFixture(LeakProtectionOff).Validate(); err != nil {
		t.Fatalf("off must validate: %v", err)
	}
	if err := leakProtectionFixture("").Validate(); err != nil {
		t.Fatalf("absent policy must validate: %v", err)
	}
	if err := leakProtectionFixture("stealth").Validate(); err == nil {
		t.Fatal("unknown mode must be refused")
	}
	c := fixture()
	c.Interfaces = nil
	c.Routes = nil
	c.Firewall = Firewall{}
	c.DNS.Upstreams = nil
	c.DNS.Records = nil
	c.DNS.LeakProtection = &LeakProtection{Mode: LeakProtectionRedirect}
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "requires a managed LAN") {
		t.Fatalf("redirect without a managed LAN must be refused, got %v", err)
	}
}

func TestRenderLeakProtectionRedirect(t *testing.T) {
	c := leakProtectionFixture(LeakProtectionRedirect)
	p, err := Render(c)
	if err != nil {
		t.Fatal(err)
	}
	// The redirect must live in the prerouting NAT chain: LAN resolver
	// traffic is forwarded traffic, and input-hook NAT redirects are
	// not supported by the kernels DuckOS targets.
	if !strings.Contains(p.NFTables, "chain prerouting {\n  type nat hook prerouting priority dstnat; policy accept;\n  iifname \"testlan0\" meta l4proto { tcp, udp } th dport 53 redirect\n") {
		t.Fatalf("prerouting DNS redirect rule missing:\n%s", p.NFTables)
	}
	if !strings.Contains(p.NFTables, `iifname "testlan0" tcp dport 853 drop`) {
		t.Fatalf("forward DoT drop rule missing:\n%s", p.NFTables)
	}
	if !strings.Contains(p.NFTables, `iifname "testlan0" tcp dport 853 drop`) {
		t.Fatalf("DoT block rule missing:\n%s", p.NFTables)
	}
	input := p.NFTables[:strings.Index(p.NFTables, "chain forward {")]
	if !strings.Contains(input, `iifname "testlan0" udp dport 53 accept`) || !strings.Contains(input, `iifname "testlan0" tcp dport 53 accept`) {
		t.Fatal("redirected DNS cannot reach the local resolver")
	}
	forward := p.NFTables[strings.Index(p.NFTables, "chain forward {"):]
	if strings.Contains(forward, `dport 53 accept`) {
		t.Fatal("DNS must not be explicitly forwarded under redirect policy")
	}
	drop := strings.Index(forward, `th dport 53 drop`)
	if drop < 0 || drop > strings.Index(forward, "ct state established,related accept") {
		t.Fatal("pre-existing DNS flow can bypass redirect")
	}
}

// Refusals must precede both broad operator allows and conntrack accepts.
// The inet rule covers IPv4 and IPv6 without a family-specific bypass.
func TestLeakProtectionPrecedesForwardAccepts(t *testing.T) {
	c := leakProtectionFixture(LeakProtectionRedirect)
	p, err := Render(c)
	if err != nil {
		t.Fatal(err)
	}
	forward := p.NFTables[strings.Index(p.NFTables, "chain forward {"):]
	refusal := strings.Index(forward, `iifname "testlan0" tcp dport 853 drop`)
	accept := strings.Index(forward, "accept")
	if refusal < 0 || accept < 0 || refusal > accept {
		t.Fatalf("DNS refusal is shadowed by an accept:\n%s", forward)
	}
}

func TestRenderWithoutLeakProtectionKeepsAcceptRules(t *testing.T) {
	for _, mode := range []string{"", LeakProtectionOff} {
		p, err := Render(leakProtectionFixture(mode))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(p.NFTables, `iifname "testlan0" udp dport 53 accept`) {
			t.Fatalf("mode %q lost the accept rule", mode)
		}
		if strings.Contains(p.NFTables, "redirect") || strings.Contains(p.NFTables, "853") {
			t.Fatalf("mode %q must not render leak protection rules", mode)
		}
	}
}

func TestLeakProtectionJSONRoundTrip(t *testing.T) {
	raw, err := json.Marshal(leakProtectionFixture(LeakProtectionRedirect))
	if err != nil {
		t.Fatal(err)
	}
	c, err := Decode(raw)
	if err != nil {
		t.Fatalf("round trip decode refused leak protection: %v", err)
	}
	if c.DNS.LeakProtection == nil || c.DNS.LeakProtection.Mode != LeakProtectionRedirect {
		t.Fatalf("leak protection lost in decode: %+v", c.DNS.LeakProtection)
	}
}

func TestLeakProtectionToggleAdmittedByManagedRoutingPair(t *testing.T) {
	before := leakProtectionFixture(LeakProtectionOff)
	next := leakProtectionFixture(LeakProtectionRedirect)
	b, _ := json.Marshal(before)
	n, _ := json.Marshal(next)
	// The leak protection toggle is a dynamic intent change: it only
	// re-renders the owned nftables table, so the managed routing
	// pair must admit it without touching the main-route/DNS-upstream
	// gate.
	if _, _, err := managedRoutingPair(b, n); err != nil {
		t.Fatalf("leak protection toggle was refused: %v", err)
	}
}
