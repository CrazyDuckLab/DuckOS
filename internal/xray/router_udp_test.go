// internal/xray/router_udp_test.go: the runtime side of the general
// UDP data plane — the transparent dokodemo listener, the shared
// routing decisions and the fail-closed default.
package xray

import (
	"context"
	"strings"
	"testing"
)

func udpIntent(udp string) *RouterIntent {
	return &RouterIntent{
		Version: 1, IPv6Mode: "explicit-only",
		Outbounds: []RouterOutbound{{ID: "up", Protocol: "socks", Address: "10.100.0.9", Port: 1080}},
		Clients: []RouterClient{{
			ID: "c1", InterfaceID: "lan0", Sources: []string{"10.50.0.64/26"},
			DefaultOutbound: "up", DNSResolver: "9.9.9.9", DNSOutbound: "up",
			OnFailure: "fail-closed", UDP: udp,
			Rules: []RouterDestinationRule{{Domains: []string{"domain:example.com"}, Outbound: "direct"}},
		}},
	}
}

func inboundByTag(t *testing.T, cfg Config, tag string) (Inbound, bool) {
	t.Helper()
	for _, in := range cfg.Inbounds {
		if in.Tag == tag {
			return in, true
		}
	}
	return Inbound{}, false
}

func TestRenderRouterUDPProxyListener(t *testing.T) {
	cfg, err := RenderRouterInto(context.Background(), Config{}, udpIntent("proxy"), nil, nil)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	in, ok := inboundByTag(t, cfg, "router-udp-c1")
	if !ok {
		t.Fatalf("udp proxy must create the transparent listener, inbounds: %+v", cfg.Inbounds)
	}
	if in.Port != 16200 {
		t.Fatalf("udp listener must use the disjoint band, got %d", in.Port)
	}
	raw := string(in.StreamSettings)
	if !strings.Contains(raw, `"tproxy":"transparent"`) || !strings.Contains(raw, `"mark":2`) {
		t.Fatalf("udp listener must be transparent with mark 2, got %s", raw)
	}
	// Domain rules and the default decision must include the udp tag.
	foundRule, foundDefault := false, false
	for _, r := range cfg.Routing.Rules {
		if r.Domains != nil && hasInboundTag(r.InboundTag, "router-udp-c1") {
			foundRule = true
		}
		if r.Domains == nil && r.Port == "" && hasInboundTag(r.InboundTag, "router-udp-c1") {
			foundDefault = true
		}
	}
	if !foundRule || !foundDefault {
		t.Fatalf("udp flows must follow explicit and default decisions (rule=%v default=%v)", foundRule, foundDefault)
	}
}

func TestRenderRouterUDPDefaultOffHasNoListener(t *testing.T) {
	for _, udp := range []string{"", "off"} {
		cfg, err := RenderRouterInto(context.Background(), Config{}, udpIntent(udp), nil, nil)
		if err != nil {
			t.Fatalf("render(%q): %v", udp, err)
		}
		if _, ok := inboundByTag(t, cfg, "router-udp-c1"); ok {
			t.Fatalf("udp=%q must not create a transparent listener", udp)
		}
	}
}

func TestRenderRouterUDPInvalidPolicyRefused(t *testing.T) {
	if _, err := RenderRouterInto(context.Background(), Config{}, udpIntent("drop"), nil, nil); err == nil {
		t.Fatal("unknown udp policy must be refused")
	}
}

func hasInboundTag(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}
