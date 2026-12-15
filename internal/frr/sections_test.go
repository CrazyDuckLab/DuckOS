package frr

// Renderer + validation tests for the VRF (P029), BFD (P033),
// LDP (P036), EVPN (P037) and PIM (P038) config sections. These
// are model tests: they verify deterministic FRR 10.x syntax and
// canonical validation. Live daemon behaviour is NOT claimed
// verified here — the apply path (vtysh -C → stage → reload)
// remains under runtime qualification.

import (
	"strings"
	"testing"
	"time"
)

func TestRenderVRF(t *testing.T) {
	out, err := Render(Config{
		Daemons: []Daemon{DaemonZebra},
		VRF: []VRF{
			{Name: "blue", Description: "customer blue", Routes: []VRFRoute{
				{Prefix: "10.2.0.0/16", Nexthop: "192.168.2.1"},
				{Prefix: "10.1.0.0/16", Nexthop: "Null0"},
			}},
			{Name: "alpha"},
		},
	})
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	for _, want := range []string{
		"vrf alpha\n", "vrf blue\n", " description customer blue\n",
		" ip route 10.1.0.0/16 Null0\n", " ip route 10.2.0.0/16 192.168.2.1\n",
		"exit-vrf\n",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in:\n%s", want, out)
		}
	}
	// Deterministic: alpha before blue.
	if strings.Index(out, "vrf alpha") > strings.Index(out, "vrf blue") {
		t.Fatalf("vrfs must render sorted by name:\n%s", out)
	}
}

func TestVRFValidation(t *testing.T) {
	for name, cfg := range map[string]Config{
		"bad-name": {Daemons: []Daemon{DaemonZebra}, VRF: []VRF{{Name: "bad name!"}}},
		"bad-prefix": {Daemons: []Daemon{DaemonZebra}, VRF: []VRF{{Name: "blue", Routes: []VRFRoute{
			{Prefix: "10.0.0.1/8", Nexthop: "Null0"}}}}},
		"bad-nexthop": {Daemons: []Daemon{DaemonZebra}, VRF: []VRF{{Name: "blue", Routes: []VRFRoute{
			{Prefix: "10.0.0.0/8", Nexthop: "not a hop!"}}}}},
		"duplicate": {Daemons: []Daemon{DaemonZebra}, VRF: []VRF{
			{Name: "blue"}, {Name: "blue"}}},
	} {
		if _, err := Render(cfg); err == nil {
			t.Fatalf("%s: expected validation error", name)
		}
	}
}

func TestRenderBFD(t *testing.T) {
	out, err := Render(Config{
		Daemons: []Daemon{DaemonZebra, DaemonBFD},
		BFD: &BFDSection{
			Profiles: []BFDProfile{
				{Name: "slow", DetectMultiplier: 3, ReceiveInterval: 300, TransmitInterval: 300},
				{Name: "fast", DetectMultiplier: 2, ReceiveInterval: 50, TransmitInterval: 50},
			},
			Peers: []BFDPeer{
				{Address: "192.0.2.2", Interface: "wan0", Profile: "fast"},
				{Address: "192.0.2.1"},
			},
		},
	})
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	for _, want := range []string{
		"bfd\n", " profile fast\n", "  detect-multiplier 2\n",
		"  receive-interval 50\n", "  transmit-interval 50\n",
		" profile slow\n", " peer 192.0.2.1\n", " peer 192.0.2.2\n",
		"  interface wan0\n", "  profile fast\n",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in:\n%s", want, out)
		}
	}
}

func TestBFDValidation(t *testing.T) {
	for name, cfg := range map[string]Config{
		"interval-low": {Daemons: []Daemon{DaemonBFD}, BFD: &BFDSection{Profiles: []BFDProfile{
			{Name: "p", ReceiveInterval: 5}}}},
		"multiplier-high": {Daemons: []Daemon{DaemonBFD}, BFD: &BFDSection{Profiles: []BFDProfile{
			{Name: "p", DetectMultiplier: 51}}}},
		"bad-peer": {Daemons: []Daemon{DaemonBFD}, BFD: &BFDSection{Peers: []BFDPeer{
			{Address: "not-an-ip"}}}},
		"duplicate-profile": {Daemons: []Daemon{DaemonBFD}, BFD: &BFDSection{Profiles: []BFDProfile{
			{Name: "p"}, {Name: "p"}}}},
	} {
		if _, err := Render(cfg); err == nil {
			t.Fatalf("%s: expected validation error", name)
		}
	}
}

func TestRenderLDP(t *testing.T) {
	out, err := Render(Config{
		Daemons: []Daemon{DaemonZebra, DaemonLDP},
		LDP: &LDPSection{
			RouterID:         "10.255.0.1",
			TransportAddress: "10.255.0.1",
			Interfaces:       []string{"wan1", "wan0"},
		},
	})
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	for _, want := range []string{
		"mpls ldp\n", " router id 10.255.0.1\n",
		" address-family ipv4\n", "  transport-address 10.255.0.1\n",
		"  interface wan0\n", "  interface wan1\n",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Index(out, "interface wan0") > strings.Index(out, "interface wan1") {
		t.Fatalf("ldp interfaces must render sorted:\n%s", out)
	}
}

func TestLDPValidation(t *testing.T) {
	for name, cfg := range map[string]Config{
		"v6-router-id":  {Daemons: []Daemon{DaemonLDP}, LDP: &LDPSection{RouterID: "2001:db8::1"}},
		"bad-transport": {Daemons: []Daemon{DaemonLDP}, LDP: &LDPSection{TransportAddress: "999.1.1.1"}},
		"bad-iface":     {Daemons: []Daemon{DaemonLDP}, LDP: &LDPSection{Interfaces: []string{"way too long interface name"}}},
	} {
		if _, err := Render(cfg); err == nil {
			t.Fatalf("%s: expected validation error", name)
		}
	}
}

func TestRenderEVPN(t *testing.T) {
	out, err := Render(Config{
		Daemons: []Daemon{DaemonZebra, DaemonBGP},
		BGP: []BGPSession{{
			Name:        "evpn-core",
			LocalAS:     65000,
			RouterID:    "10.0.0.1",
			IPv4Unicast: true,
			Neighbors:   []Neighbor{{Address: "10.0.0.2", RemoteAS: 65000}},
			EVPN: &BGPEVPN{
				AdvertiseAllVNI: true,
				VNIs: []EVPNVNI{
					{VNI: 24, ImportTargets: []string{"65000:24"}, ExportTargets: []string{"65000:24"}},
					{VNI: 10, ExportTargets: []string{"65000:10"}},
				},
			},
		}},
	})
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	for _, want := range []string{
		" vni 10\n", " vni 24\n", "  route-target export 65000:10\n",
		"  route-target import 65000:24\n", "  route-target export 65000:24\n",
		" address-family l2vpn evpn\n", "  neighbor 10.0.0.2 activate\n",
		"  advertise-all-vni\n", " exit-address-family\n",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in:\n%s", want, out)
		}
	}
	// vni 10 must render before vni 24 (sorted).
	if strings.Index(out, "vni 10") > strings.Index(out, "vni 24") {
		t.Fatalf("vnis must render sorted:\n%s", out)
	}
}

func TestEVPNValidation(t *testing.T) {
	for name, cfg := range map[string]Config{
		"vni-zero": {Daemons: []Daemon{DaemonBGP}, BGP: []BGPSession{{
			Name: "x", LocalAS: 1, IPv4Unicast: true,
			EVPN: &BGPEVPN{VNIs: []EVPNVNI{{VNI: 0}}}}}},
		"vni-too-big": {Daemons: []Daemon{DaemonBGP}, BGP: []BGPSession{{
			Name: "x", LocalAS: 1, IPv4Unicast: true,
			EVPN: &BGPEVPN{VNIs: []EVPNVNI{{VNI: 16777216}}}}}},
		"bad-rt": {Daemons: []Daemon{DaemonBGP}, BGP: []BGPSession{{
			Name: "x", LocalAS: 1, IPv4Unicast: true,
			EVPN: &BGPEVPN{VNIs: []EVPNVNI{{VNI: 24, ImportTargets: []string{"no-colon"}}}}}}},
		"duplicate-vni": {Daemons: []Daemon{DaemonBGP}, BGP: []BGPSession{{
			Name: "x", LocalAS: 1, IPv4Unicast: true,
			EVPN: &BGPEVPN{VNIs: []EVPNVNI{{VNI: 24}, {VNI: 24}}}}}},
	} {
		if _, err := Render(cfg); err == nil {
			t.Fatalf("%s: expected validation error", name)
		}
	}
}

func TestRenderPIM(t *testing.T) {
	out, err := Render(Config{
		Daemons: []Daemon{DaemonZebra, DaemonPIM},
		PIM: &PIMSection{
			RPs: []PIMRP{
				{Address: "10.0.0.1", Groups: []string{"239.1.0.0/16", "239.0.0.0/16"}},
				{Address: "10.0.0.2"},
			},
			Interfaces: []string{"lan1", "lan0"},
		},
	})
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	for _, want := range []string{
		"router pim\n", " rp address 10.0.0.1 239.0.0.0/16\n",
		" rp address 10.0.0.1 239.1.0.0/16\n", " rp address 10.0.0.2\n",
		"interface lan0\n ip pim sm\n", "interface lan1\n ip pim sm\n",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in:\n%s", want, out)
		}
	}
}

func TestPIMValidation(t *testing.T) {
	for name, cfg := range map[string]Config{
		"v6-rp": {Daemons: []Daemon{DaemonPIM}, PIM: &PIMSection{RPs: []PIMRP{
			{Address: "2001:db8::1"}}}},
		"bad-group": {Daemons: []Daemon{DaemonPIM}, PIM: &PIMSection{RPs: []PIMRP{
			{Address: "10.0.0.1", Groups: []string{"239.0.0.5/16"}}}}},
		"bad-iface": {Daemons: []Daemon{DaemonPIM}, PIM: &PIMSection{Interfaces: []string{"!!"}}},
	} {
		if _, err := Render(cfg); err == nil {
			t.Fatalf("%s: expected validation error", name)
		}
	}
}

func TestRenderAllSectionsDeterministic(t *testing.T) {
	cfg := Config{
		Daemons: []Daemon{DaemonZebra, DaemonBGP, DaemonBFD, DaemonLDP, DaemonPIM},
		BGP: []BGPSession{{
			Name: "core", LocalAS: 65000, RouterID: "10.0.0.1", IPv4Unicast: true,
			Neighbors: []Neighbor{{Address: "10.0.0.2", RemoteAS: 65000}},
			EVPN:      &BGPEVPN{AdvertiseAllVNI: true, VNIs: []EVPNVNI{{VNI: 24}}},
		}},
		OSPF: []OSPFInstance{{Name: "core", RouterID: "10.0.0.1", Areas: []OSPFArea{
			{ID: "0.0.0.0", Networks: []Network{{Prefix: "10.1.0.0/16"}}}}},
		},
		VRF: []VRF{{Name: "blue", Routes: []VRFRoute{{Prefix: "10.9.0.0/16", Nexthop: "Null0"}}}},
		BFD: &BFDSection{Profiles: []BFDProfile{{Name: "wan", DetectMultiplier: 3, ReceiveInterval: 300, TransmitInterval: 300}},
			Peers: []BFDPeer{{Address: "192.0.2.1", Interface: "wan0", Profile: "wan"}}},
		LDP: &LDPSection{RouterID: "10.255.0.1", TransportAddress: "10.255.0.1", Interfaces: []string{"wan0"}},
		PIM: &PIMSection{RPs: []PIMRP{{Address: "10.0.0.1"}}, Interfaces: []string{"lan0"}},
	}
	a, err := Render(cfg)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	b, err := Render(cfg)
	if err != nil {
		t.Fatalf("render twice: %v", err)
	}
	if a != b {
		t.Fatalf("render is not deterministic")
	}
	// Section order: bgp → ospf → vrf → bfd → mpls ldp → router pim.
	order := []string{
		"router bgp 65000", "router ospf core", "vrf blue",
		"bfd\n", "mpls ldp\n", "router pim\n",
	}
	last := -1
	for _, want := range order {
		i := strings.Index(a, want)
		if i < 0 {
			t.Fatalf("missing %q in:\n%s", want, a)
		}
		if i < last {
			t.Fatalf("section %q out of order", want)
		}
		last = i
	}
}

func TestManagerWantsDaemon(t *testing.T) {
	m := NewManager(time.Now)
	if m.WantsDaemon(DaemonBFD) {
		t.Fatalf("empty config must not want bfdd")
	}
	if err := m.Set(Config{Daemons: []Daemon{DaemonZebra, DaemonBFD}}); err != nil {
		t.Fatalf("set: %v", err)
	}
	if !m.WantsDaemon(DaemonBFD) || m.WantsDaemon(DaemonPIM) {
		t.Fatalf("wants-daemon mismatch")
	}
}
