package network

import (
	"strings"
	"testing"

	"github.com/CrazyDuckLab/DuckOS/internal/xray"
)

func proxyNetworkFixture() Config {
	return Config{Version: 1, Interfaces: []Interface{{ID: "lan", Name: "lan0", Role: "lan", Kind: "physical", MTU: 1500, Management: true, DHCPClient: "none", Addresses: []string{"10.0.1.1/24", "2001:db8:1::1/64"}}, {ID: "wan", Name: "wan0", Role: "wan", Kind: "physical", MTU: 1500, DHCPClient: "none", Addresses: []string{"10.0.2.1/24"}}}, DNS: DNS{Upstreams: []string{"192.0.2.53"}, LeakProtection: &LeakProtection{Mode: LeakProtectionRedirect}}, Firewall: Firewall{Rules: []Rule{{ID: "internet", From: "lan", To: "wan", Protocol: "any", Action: "accept"}}}, XrayRouting: &xray.RouterIntent{Version: 1, IPv6Mode: "explicit-only", Outbounds: []xray.RouterOutbound{{ID: "edge", Protocol: "socks", Address: "10.0.2.2", Port: 1080}}, Clients: []xray.RouterClient{{ID: "client", InterfaceID: "lan", Sources: []string{"10.0.1.2/32", "2001:db8:1::2/128"}, DefaultOutbound: "edge", DNSResolver: "192.0.2.53", DNSOutbound: "edge", OnFailure: "fail-closed"}}}}
}
func TestRouterNetworkScopesAndFailClosedOrdering(t *testing.T) {
	c := proxyNetworkFixture()
	plan, err := Render(c)
	if err != nil {
		t.Fatal(err)
	}
	forward := strings.Split(strings.Split(plan.NFTables, "chain forward {")[1], "chain prerouting")[0]
	if strings.Index(forward, `ip saddr 10.0.1.2/32 counter drop`) > strings.Index(forward, "ct state established,related accept") {
		t.Fatal("old conntrack can bypass proxy policy")
	}
	if !strings.Contains(forward, `iifname "lan0" meta nfproto ipv6 counter drop`) {
		t.Fatal("unmatched IPv6 may bypass IPv4-selected client policy")
	}
	if !strings.Contains(plan.NFTables, `ct status dnat tcp dport { 16000, 16001 } accept`) {
		t.Fatal("redirected TCP/DNS listener admission absent")
	}
	if !strings.Contains(plan.NFTables, `th dport 53 redirect to :16001`) {
		t.Fatal("selected DNS is not intercepted before generic resolver redirect")
	}
	if strings.Contains(plan.NFTables, "table main") {
		t.Fatal("proxy renderer mutated main routing")
	}
	c.XrayRouting.Clients[0].InterfaceID = "wan"
	if err := c.Validate(); err == nil {
		t.Fatal("WAN source admitted")
	}
	c = proxyNetworkFixture()
	c.XrayRouting.Clients[0].Sources = []string{"198.51.100.1/32"}
	if err := c.Validate(); err == nil {
		t.Fatal("source outside owned LAN admitted")
	}
	c = proxyNetworkFixture()
	c.DNS.LeakProtection = nil
	if err := c.Validate(); err == nil {
		t.Fatal("missing DNS protection admitted")
	}
}
