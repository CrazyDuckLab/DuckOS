package xray

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func routerTestIntent() *RouterIntent {
	return &RouterIntent{Version: 1, IPv6Mode: "explicit-only", Outbounds: []RouterOutbound{{ID: "edge", Protocol: "socks", Address: "10.0.2.2", Port: 1080}}, Clients: []RouterClient{{ID: "client", InterfaceID: "lan", Sources: []string{"10.0.1.2/32", "2001:db8:1::2/128"}, DefaultOutbound: "edge", DNSResolver: "192.0.2.53", DNSOutbound: "edge", OnFailure: "fail-closed", Rules: []RouterDestinationRule{{Domains: []string{"full:direct.example"}, Outbound: "direct"}}}}}
}
func TestRouterIntentRejectsLeaksAndUnsupportedInputs(t *testing.T) {
	for name, mutate := range map[string]func(*RouterIntent){
		"IPv6 implicit":          func(i *RouterIntent) { i.IPv6Mode = "" },
		"direct DNS for VPN":     func(i *RouterIntent) { i.Clients[0].DNSOutbound = "direct" },
		"missing failure choice": func(i *RouterIntent) { i.Clients[0].OnFailure = "" },
		"UDP transport":          func(i *RouterIntent) { i.Outbounds[0].Protocol = "tproxy" },
		"public unauth SOCKS":    func(i *RouterIntent) { i.Outbounds[0].Address = "8.8.8.8" },
		"hostname bootstrap":     func(i *RouterIntent) { i.Outbounds[0].Address = "proxy.example" },
		"unknown outbound":       func(i *RouterIntent) { i.Clients[0].DefaultOutbound = "missing" },
		"wildcard source":        func(i *RouterIntent) { i.Clients[0].Sources = []string{"0.0.0.0/0"} },
		"overlap source":         func(i *RouterIntent) { i.Clients[0].Sources = append(i.Clients[0].Sources, "10.0.1.2/32") },
		"domain regex":           func(i *RouterIntent) { i.Clients[0].Rules[0].Domains = []string{"regexp:.*"} },
		"ambiguous selectors":    func(i *RouterIntent) { i.Clients[0].Rules[0].CIDRs = []string{"192.0.2.0/24"} },
	} {
		t.Run(name, func(t *testing.T) {
			i := routerTestIntent()
			mutate(i)
			if err := i.Validate(); err == nil {
				t.Fatal("unsafe/unsupported intent accepted")
			}
		})
	}
}
func TestRouterRenderRetainsLegacyAndHasNoImplicitDirectFallback(t *testing.T) {
	i := routerTestIntent()
	base := Config{Inbounds: []Inbound{{Tag: "legacy", Port: 443}}, Outbounds: []Outbound{{Tag: "direct", Protocol: "freedom"}}, Routing: &Routing{Rules: []RoutingRule{{Type: "field", OutboundTag: "direct"}}}}
	cfg, err := RenderRouterInto(context.Background(), base, i, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Inbounds) != 3 || len(cfg.Routing.Rules) != 5 {
		t.Fatalf("lost legacy/runtime bindings: %+v", cfg)
	}
	if len(base.Inbounds) != 1 || len(base.Routing.Rules) != 1 {
		t.Fatal("renderer mutated accepted base config")
	}
	for _, in := range cfg.Inbounds {
		if strings.HasPrefix(in.Tag, "router-tcp-") && (in.Sniffing == nil || !in.Sniffing.RouteOnly) {
			t.Fatal("sniffing could trigger unintended host DNS resolution")
		}
	}
	// Last rule for this TCP inbound remains the selected proxy, before the
	// old direct catch-all. DNS always has its explicit selected outbound.
	if cfg.Routing.Rules[0].OutboundTag != "router-out-edge" || cfg.Routing.Rules[3].OutboundTag != "router-out-edge" {
		t.Fatal("proxy rules fell through to direct")
	}
	closed, err := RenderRouterInto(context.Background(), Config{}, i, nil, map[string]bool{"edge": true})
	if err != nil {
		t.Fatal(err)
	}
	if closed.Routing.Rules[0].OutboundTag != "block" {
		t.Fatal("failed tunnel enabled implicit direct DNS")
	}
	i.Clients[0].OnFailure = "fallback-direct"
	fallback, err := RenderRouterInto(context.Background(), Config{}, i, nil, map[string]bool{"edge": true})
	if err != nil {
		t.Fatal(err)
	}
	if fallback.Routing.Rules[0].OutboundTag != "direct" {
		t.Fatal("explicit authorized fallback was ignored")
	}
}
func TestRouterVLESSUsesPurposeBoundSecretAndVerifiedTLS(t *testing.T) {
	i := routerTestIntent()
	i.Outbounds[0] = RouterOutbound{ID: "edge", Protocol: "vless-tls", Address: "192.0.2.2", Port: 443, ServerName: "edge.example", Credential: &KeyRef{VaultID: "v", Revision: "r", KeyID: "k"}}
	cfg, err := RenderRouterInto(t.Context(), Config{}, i, func(_ context.Context, _ KeyRef, purpose string) ([]byte, error) {
		if purpose != "xray-credential" {
			t.Fatal("wrong secret purpose")
		}
		return []byte("11111111-2222-3333-4444-555555555555"), nil
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(cfg)
	if !strings.Contains(string(raw), `"allowInsecure":false`) {
		t.Fatal("TLS verification disabled")
	}
	if _, err := RenderRouterInto(t.Context(), Config{}, i, nil, nil); err == nil {
		t.Fatal("missing secret resolver bypassed")
	}
}
