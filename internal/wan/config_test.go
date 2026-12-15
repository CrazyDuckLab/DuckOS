package wan

import (
	"strings"
	"testing"
)

func staticProvider() Provider {
	return Provider{
		ID: "uplink-1", Name: "Primary", Link: "eth-wan", Mode: ModeStatic, Enabled: true,
		MAC:    MACConfig{Source: MACSourceHardware},
		Static: &StaticConfig{Address: "203.0.113.2/32", Gateway: "203.0.113.1", DNSServers: []string{"9.9.9.9"}},
	}
}

func TestValidProviderComplete(t *testing.T) {
	if err := ValidProviderComplete(staticProvider()); err != nil {
		t.Fatalf("static provider rejected: %v", err)
	}
	dhcp := Provider{ID: "uplink-dhcp", Name: "DHCP", Link: "eth-wan", Mode: ModeDHCP, Enabled: true, MAC: MACConfig{Source: MACSourceHardware}}
	if err := ValidProviderComplete(dhcp); err != nil {
		t.Fatalf("dhcp provider rejected: %v", err)
	}
	// DHCP must not carry a static sub-config.
	bad := dhcp
	bad.Static = &StaticConfig{Address: "203.0.113.2/24"}
	if err := ValidProviderComplete(bad); err == nil {
		t.Fatal("dhcp with static accepted")
	}
}

func TestStaticValidation(t *testing.T) {
	cases := []func(*StaticConfig) string{
		func(s *StaticConfig) string { s.Address = ""; return "missing address" },
		func(s *StaticConfig) string { s.Address = "203.0.113.2"; return "address without prefix" },
		func(s *StaticConfig) string { s.Address = "203.0.113.2/24"; return "unmasked" }, // host bits set
		func(s *StaticConfig) string { s.Address = "0.0.0.0/0"; return "unspecified" },
		func(s *StaticConfig) string { s.Gateway = "not-an-ip"; return "bad gateway" },
		func(s *StaticConfig) string { s.Gateway = "::1"; return "family mismatch" },
		func(s *StaticConfig) string { s.DNSServers = make([]string, MaxDNSServers+1); return "dns overflow" },
		func(s *StaticConfig) string { s.DNSServers = []string{"nope"}; return "bad dns" },
		func(s *StaticConfig) string { s.DNSServers = []string{"224.0.0.1"}; return "multicast dns" },
	}
	for _, mutate := range cases {
		s := StaticConfig{Address: "203.0.113.2/32", Gateway: "203.0.113.1"}
		want := mutate(&s)
		if err := s.Valid(); err == nil {
			t.Fatalf("case %q accepted", want)
		}
	}
}

func TestPPPoEStagingValidation(t *testing.T) {
	ok := Provider{ID: "up1", Link: "eth1", Mode: ModePPPoE, MAC: MACConfig{Source: MACSourceHardware}, PPPoE: &PPPoEConfig{Username: "u@isp", PasswordRef: "r", Keepalive: 15}, MTU: MTUConfig{MTU: 1492, MRU: 1492, MSSClamp: true}}
	if err := ValidProviderComplete(ok); err != nil {
		t.Fatalf("valid pppoe refused: %v", err)
	}
	bad := []Provider{
		func() Provider { p := ok; p.PPPoE.Keepalive = -1; return p }(),
		func() Provider { p := ok; p.MTU.MTU = 9000; return p }(),
		func() Provider { p := ok; p.Static = &StaticConfig{Address: "10.0.0.2/24"}; return p }(),
		func() Provider { p := ok; p.L2TP = &L2TPConfig{Server: "x", Username: "u", PasswordRef: "r"}; return p }(),
	}
	for i, p := range bad {
		if err := ValidProviderComplete(p); err == nil {
			t.Errorf("case %d must be refused", i)
		}
	}
}

func TestL2TPStagingValidationAndIPsecRefusal(t *testing.T) {
	ok := Provider{ID: "up2", Link: "eth2", Mode: ModeL2TP, MAC: MACConfig{Source: MACSourceHardware}, L2TP: &L2TPConfig{Server: "lns.isp.example", Username: "u", PasswordRef: "r"}}
	if err := ValidProviderComplete(ok); err != nil {
		t.Fatalf("valid l2tp refused: %v", err)
	}
	ipsec := ok
	ipsec.L2TP.PSKRef = "psk"
	err := ValidProviderComplete(ipsec)
	if err == nil || !strings.Contains(err.Error(), "not supported") {
		t.Fatalf("L2TP/IPsec must be refused explicitly, got %v", err)
	}
	bad := []Provider{
		func() Provider { p := ok; p.L2TP.Server = "bad_host"; return p }(),
		func() Provider { p := ok; p.L2TP.Server = ""; return p }(),
		func() Provider { p := ok; p.MTU.MTU = 1500; return p }(),
		func() Provider { p := ok; p.PPPoE = &PPPoEConfig{Username: "u", PasswordRef: "r"}; return p }(),
	}
	for i, p := range bad {
		if err := ValidProviderComplete(p); err == nil {
			t.Errorf("case %d must be refused", i)
		}
	}
}
