// internal/network/xray_udp_test.go: general-UDP TPROXY data plane
// contracts in the kernel renderer — the mangle chain, the mark
// admission and the fail-closed default.
package network

import (
	"strings"
	"testing"

	"github.com/CrazyDuckLab/DuckOS/internal/xray"
)

func udpProxyConfig(udp string) Config {
	return Config{
		Version: 1,
		Interfaces: []Interface{
			{ID: "mgmt0", Name: "mgmt0", Role: "lan", Kind: "bridge", MTU: 1500, Management: true, DHCPClient: "none", Addresses: []string{"10.0.0.1/24"}},
			{ID: "mgmtlink", Name: "mgmtlink", Role: "lan", Kind: "physical", Parent: "mgmt0", MTU: 1500, DHCPClient: "none"},
			{ID: "lan0", Name: "lan0", Role: "lan", Kind: "bridge", MTU: 1500, DHCPClient: "none", Addresses: []string{"10.50.0.1/24"}},
			{ID: "lanlink", Name: "lanlink", Role: "lan", Kind: "physical", Parent: "lan0", MTU: 1500, DHCPClient: "none"},
			{ID: "wan0", Name: "wan0", Role: "wan", Kind: "physical", MTU: 1500, DHCPClient: "ipv4"},
		},
		DNS: DNS{Upstreams: []string{"9.9.9.9"}, LeakProtection: &LeakProtection{Mode: LeakProtectionRedirect}},
		XrayRouting: &xray.RouterIntent{
			Version: 1, IPv6Mode: "explicit-only",
			Outbounds: []xray.RouterOutbound{{ID: "up", Protocol: "socks", Address: "10.100.0.9", Port: 1080}},
			Clients: []xray.RouterClient{{
				ID: "c1", InterfaceID: "lan0", Sources: []string{"10.50.0.64/26"},
				DefaultOutbound: "up", DNSResolver: "9.9.9.9", DNSOutbound: "up",
				OnFailure: "fail-closed", UDP: udp,
			}},
		},
	}
}

func TestRenderUDPProxyOffKeepsFailClosed(t *testing.T) {
	c := udpProxyConfig("")
	plan, err := Render(c)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if strings.Contains(plan.NFTables, "tproxy") {
		t.Fatal("udp off must not emit a tproxy chain")
	}
	if !strings.Contains(plan.NFTables, `iifname "lan0" ip saddr 10.50.0.64/26 counter drop`) {
		t.Fatal("udp off keeps the fail-closed forward guard")
	}
}

func TestRenderUDPProxyEmitsTProxyChain(t *testing.T) {
	c := udpProxyConfig("proxy")
	plan, err := Render(c)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if !strings.Contains(plan.NFTables, "chain tproxy-prerouting") {
		t.Fatalf("udp proxy must emit the tproxy mangle chain:\n%s", plan.NFTables)
	}
	if !strings.Contains(plan.NFTables, "tproxy ip to :16200 meta mark set 2") {
		t.Fatal("the mangle chain must tproxy to the client's UDP port and stamp mark 2")
	}
	// DNS stays owned by the NAT redirect.
	if !strings.Contains(plan.NFTables, "th dport != 53 tproxy ip to :16200") {
		t.Fatal("udp 53 must be excluded from the tproxy chain")
	}
	// Input admits the marked flows.
	if !strings.Contains(plan.NFTables, "meta l4proto udp meta mark 2 accept") {
		t.Fatal("the input chain must accept marked tproxy flows")
	}
}

func TestRenderUDPProxyOffOmitsInputMarkAdmission(t *testing.T) {
	c := udpProxyConfig("off")
	plan, err := Render(c)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if strings.Contains(plan.NFTables, "meta mark 2 accept") {
		t.Fatal("udp off must not admit the tproxy mark through input")
	}
}

func TestRenderUDPProxyInvalidPolicyRejected(t *testing.T) {
	c := udpProxyConfig("drop")
	if _, err := Render(c); err == nil {
		t.Fatal("an unknown UDP policy must be refused")
	}
}
