package network

import (
	"encoding/json"
	"strings"
	"testing"
)

func pppConfig(PPP *PPPSettings) Config {
	return Config{
		Version: 1,
		Interfaces: []Interface{
			{ID: "mgmt", Name: "eth0", Role: "lan", Kind: "physical", MTU: 1500, Addresses: []string{"192.168.1.1/24"}, DHCPClient: "none", Management: true},
			{ID: "up1", Name: "eth1", Role: "wan", Kind: "physical", MTU: 1492, DHCPClient: "none", PPP: PPP},
		},
		Firewall: Firewall{Masquerade: []string{"up1"}},
		DNS:      DNS{},
	}
}

func pppoeSettings() *PPPSettings {
	return &PPPSettings{Protocol: "pppoe", Username: "user@isp.example", PasswordRef: "vault://wan/pppoe-1"}
}

func TestRenderPPPoEPlan(t *testing.T) {
	c := pppConfig(pppoeSettings())
	plan, err := Render(c)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if len(plan.PPP) != 2 {
		t.Fatalf("expected peer + unit artifacts, got %v", plan.PPP)
	}
	peer, ok := plan.PPP["duckos-wan-up1.peer"]
	if !ok {
		t.Fatalf("peer artifact missing: %v", plan.PPP)
	}
	for _, want := range []string{"plugin rp-pppoe.so eth1", "user \"user@isp.example\"", "mtu 1492", "mru 1492", "defaultroute", "usepeerdns", "persist"} {
		if !strings.Contains(peer, want) {
			t.Errorf("peer artifact misses %q:\n%s", want, peer)
		}
	}
	if strings.Contains(peer, "password") || strings.Contains(peer, "secret") {
		t.Errorf("peer artifact must not embed secrets:\n%s", peer)
	}
	unit := plan.PPP["duckos-wan-up1.service"]
	if unit == "" || !strings.Contains(unit, "pppd file /var/lib/duckos-agent/wan-ppp/up1.peer") {
		t.Errorf("unit artifact wrong:\n%s", unit)
	}
	// The ppp device name is stable and firewall-facing: input policy
	// and masquerade must address the ppp unit, never the raw NIC.
	dev := PPPDeviceName(c.Interfaces[1])
	if len(dev) > 15 {
		t.Fatalf("ppp device name exceeds 15 chars: %s", dev)
	}
	if !strings.Contains(plan.NFTables, "iifname != { \"eth0\", \""+dev+"\" } accept") {
		t.Errorf("input chain must treat the ppp device as managed:\n%s", plan.NFTables)
	}
	if !strings.Contains(plan.NFTables, "oifname \""+dev+"\"") {
		t.Errorf("masquerade must egress the ppp device:\n%s", plan.NFTables)
	}
	if strings.Contains(plan.NFTables, "oifname \"eth1\"") {
		t.Errorf("masquerade must not egress the raw NIC:\n%s", plan.NFTables)
	}
}

func TestRenderPPPoEMSSClamp(t *testing.T) {
	s := pppoeSettings()
	s.MSSClamp = true
	s.MSSClampPMTU = true
	plan, err := Render(pppConfig(s))
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if !strings.Contains(plan.NFTables, "tcp option maxseg size set rt mtu") {
		t.Errorf("missing PMTU clamp rule:\n%s", plan.NFTables)
	}
}

func TestRenderL2TPPlan(t *testing.T) {
	s := &PPPSettings{Protocol: "l2tp", Username: "user", PasswordRef: "vault://wan/l2tp-1", Server: "lns.isp.example"}
	plan, err := Render(pppConfig(s))
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if len(plan.PPP) != 2 {
		t.Fatalf("expected xl2tpd + peer artifacts, got %v", plan.PPP)
	}
	conf := plan.PPP["duckos-wan-up1.xl2tpd"]
	for _, want := range []string{"[lac up1]", "lns = lns.isp.example", "autodial = yes", "pppoptfile = /var/lib/duckos-agent/wan-ppp/duckos-wan-up1.peer"} {
		if !strings.Contains(conf, want) {
			t.Errorf("xl2tpd artifact misses %q:\n%s", want, conf)
		}
	}
	if strings.Contains(conf, "ipsec") || strings.Contains(conf, "PSK") || strings.Contains(conf, "psk") {
		t.Errorf("plain L2TP artifact must not carry IPsec stanzas:\n%s", conf)
	}
	if _, ok := plan.PPP["duckos-wan-up1.service"]; ok {
		t.Errorf("L2TP must reuse the shared xl2tpd unit, not a per-provider unit")
	}
}

func TestPPPValidationMatrix(t *testing.T) {
	cases := []struct {
		name string
		ppp  *PPPSettings
		ok   bool
	}{
		{"ok pppoe", pppoeSettings(), true},
		{"ok l2tp", &PPPSettings{Protocol: "l2tp", Username: "u", PasswordRef: "r", Server: "10.0.0.1"}, true},
		{"pppoe with server", &PPPSettings{Protocol: "pppoe", Username: "u", PasswordRef: "r", Server: "x"}, false},
		{"l2tp without server", &PPPSettings{Protocol: "l2tp", Username: "u", PasswordRef: "r"}, false},
		{"l2tp with pppoe discovery", &PPPSettings{Protocol: "l2tp", Username: "u", PasswordRef: "r", Server: "s", ServiceName: "svc"}, false},
		{"unknown protocol", &PPPSettings{Protocol: "pptp", Username: "u", PasswordRef: "r"}, false},
		{"no password ref", &PPPSettings{Protocol: "pppoe", Username: "u"}, false},
		{"bad username", &PPPSettings{Protocol: "pppoe", Username: "bad user\n", PasswordRef: "r"}, false},
		{"injection service name", &PPPSettings{Protocol: "pppoe", Username: "u", PasswordRef: "r", ServiceName: "a\nb"}, false},
		{"l2tp bad server", &PPPSettings{Protocol: "l2tp", Username: "u", PasswordRef: "r", Server: "bad host"}, false},
		{"mss clamp pmtu alone", func() *PPPSettings { s := pppoeSettings(); s.MSSClampPMTU = true; return s }(), false},
	}
	for _, tc := range cases {
		err := pppConfig(tc.ppp).Validate()
		if tc.ok != (err == nil) {
			t.Errorf("%s: unexpected validation result: %v", tc.name, err)
		}
	}
}

func TestPPPRejectsNonPhysicalOrAddressedUplink(t *testing.T) {
	c := pppConfig(pppoeSettings())
	c.Interfaces[1].Role = "lan"
	if err := c.Validate(); err == nil {
		t.Error("PPP on a LAN interface must be refused")
	}
	c = pppConfig(pppoeSettings())
	c.Interfaces[1].Addresses = []string{"10.10.0.2/24"}
	if err := c.Validate(); err == nil {
		t.Error("PPP uplink with static addresses must be refused")
	}
	c = pppConfig(pppoeSettings())
	c.Interfaces[1].Kind = "bridge"
	if err := c.Validate(); err == nil {
		t.Error("PPP over a bridge must be refused")
	}
}

func TestPPPConfigJSONRoundTripUnknownFields(t *testing.T) {
	raw, err := json.Marshal(pppConfig(pppoeSettings()))
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if _, err := Decode(raw); err != nil {
		t.Fatalf("decode: %v", err)
	}
	bad := strings.Replace(string(raw), "\"protocol\":\"pppoe\"", "\"protocol\":\"pppoe\",\"exploit\":1", 1)
	if _, err := Decode(json.RawMessage(bad)); err == nil {
		t.Error("unknown PPP fields must be refused")
	}
}

func TestPPPSecretRequests(t *testing.T) {
	reqs := PPPSecretRequests(pppConfig(pppoeSettings()))
	if len(reqs) != 1 || reqs[0].ID != "up1" || reqs[0].Username != "user@isp.example" || reqs[0].PasswordRef != "vault://wan/pppoe-1" {
		t.Fatalf("unexpected secret requests: %+v", reqs)
	}
}

func TestValidatePPPPlan(t *testing.T) {
	if err := validatePPPPlan(map[string]string{"duckos-wan-up1.peer": "ok"}); err != nil {
		t.Fatalf("valid plan refused: %v", err)
	}
	if err := validatePPPPlan(map[string]string{"../escape.peer": "x"}); err == nil {
		t.Error("path traversal must be refused")
	}
	if err := validatePPPPlan(map[string]string{"duckos-wan-up1.peer": "password \"hunter2\""}); err == nil {
		t.Error("secrets in artifacts must be refused")
	}
	if err := validatePPPPlan(map[string]string{"up1.txt": "x"}); err == nil {
		t.Error("foreign suffixes must be refused")
	}
}

func TestPPPDeviceNameStableAndUnique(t *testing.T) {
	a := pppConfig(pppoeSettings()).Interfaces[1]
	b := a
	b.ID = "up2"
	if PPPDeviceName(a) != PPPDeviceName(a) {
		t.Fatal("device name must be deterministic")
	}
	if PPPDeviceName(a) == PPPDeviceName(b) {
		t.Fatal("distinct IDs must map to distinct devices")
	}
}
