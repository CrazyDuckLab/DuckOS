package dhcpsnoop

import (
	"context"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fakeApplier struct {
	checkErr error
	applyErr error
	batches  [][]byte
}

func (f *fakeApplier) Check(batch []byte) error {
	f.batches = append(f.batches, append([]byte(nil), batch...))
	return f.checkErr
}

func (f *fakeApplier) Apply(batch []byte) error {
	if f.applyErr != nil {
		return f.applyErr
	}
	return nil
}

func (f *fakeApplier) Ruleset(ctx context.Context) (string, error) { return "", nil }

func testCtx() context.Context { return context.Background() }

func TestRenderBatchDisabledDestroysTable(t *testing.T) {
	cfg := EnforcementConfig{SchemaVersion: 1, Enabled: false}
	batch, err := RenderBatch(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	if string(batch) != "destroy table bridge duckos_snoop\n" {
		t.Fatalf("disabled batch: %q", string(batch))
	}
}

func TestRenderBatchUntrustedPortsFilterDHCPAndARP(t *testing.T) {
	cfg := EnforcementConfig{SchemaVersion: 1, Enabled: true, Bridge: "br-lan", LeaseFile: "/var/lib/duckos-dnsmasq/leases",
		Ports: []SnoopPort{{Name: "lan1", Trusted: false}, {Name: "lan2", Trusted: true}}}
	bindings := []Binding{mustIP(t, "10.0.0.5"), {IP: mustIP(t, "10.0.0.9").IP, MAC: "02:99:88:77:66:55"}}
	batch, err := RenderBatch(cfg, bindings)
	if err != nil {
		t.Fatal(err)
	}
	s := string(batch)
	if !strings.Contains(s, "table bridge duckos_snoop") {
		t.Fatal("bridge family table missing")
	}
	// Only the untrusted port gets a chain.
	if strings.Contains(s, "ingress_lan2") {
		t.Fatal("trusted port must not be filtered")
	}
	if !strings.Contains(s, "device \"lan1\"") {
		t.Fatal("chain must bind the port device")
	}
	if !strings.Contains(s, "udp dport 67 counter drop") {
		t.Fatal("DHCP server filtering missing")
	}
	if !strings.Contains(s, "arp saddr ip . ether saddr != { 10.0.0.5 . aa:bb:cc:dd:ee:ff, 10.0.0.9 . 02:99:88:77:66:55 } counter drop") {
		t.Fatalf("DAI binding validation missing: %s", s)
	}
	if !strings.Contains(s, "arp saddr ip 0.0.0.0 counter accept") {
		t.Fatal("gratuitous probes must pass")
	}
}

func mustIP(t *testing.T, s string) Binding {
	t.Helper()
	ip, err := netip.ParseAddr(s)
	if err != nil {
		t.Fatal(err)
	}
	return Binding{IP: ip, MAC: "aa:bb:cc:dd:ee:ff"}
}

func TestValidateRefusesMgmtLockout(t *testing.T) {
	cfg := EnforcementConfig{SchemaVersion: 1, Enabled: true, Bridge: "br-lan", LeaseFile: "/x/leases",
		Ports: []SnoopPort{{Name: "mgmt0", Trusted: false}}}
	err := cfg.ValidateRefusesMgmt([]string{"mgmt0"})
	if err == nil || !strings.Contains(err.Error(), "management") {
		t.Fatalf("management lockout must be refused: %v", err)
	}
	// Trusted marking of the same port is fine.
	cfg.Ports[0].Trusted = true
	if err := cfg.ValidateRefusesMgmt([]string{"mgmt0"}); err != nil {
		t.Fatalf("trusted mgmt port must pass: %v", err)
	}
}

func TestManagerApplyPreflightFailureFailsClosed(t *testing.T) {
	dir := t.TempDir()
	applier := &fakeApplier{checkErr: errors.New("syntax error at line 3: arp expression unsupported by this kernel")}
	m := NewEnforcementManager(dir, applier, "")
	m.Apply(testCtx(), EnforcementConfig{SchemaVersion: 1, Enabled: true, Bridge: "br-lan", LeaseFile: "/x/leases",
		Ports: []SnoopPort{{Name: "lan1"}}})
	// The journal must NOT record the enabled state: the kernel never
	// accepted the batch.
	stored, err := os.ReadFile(filepath.Join(dir, "dhcp-snoop.json"))
	if err == nil && strings.Contains(string(stored), `"enabled":true`) {
		t.Fatalf("journal must not record state the kernel refused: %s", stored)
	}
}

func TestBindingsFromLeases(t *testing.T) {
	dir := t.TempDir()
	lease := filepath.Join(dir, "leases")
	if err := os.WriteFile(lease, []byte("1700000000 aa:bb:cc:dd:ee:ff 10.0.0.5 host1 01:02\n1700000000 02:99:88:77:66:55 10.0.0.9 host2 *\n# comment\njunk\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	bindings := bindingsFromLeases(lease)
	if len(bindings) != 2 {
		t.Fatalf("bindings: %+v", bindings)
	}
	if bindings[0].IP.String() != "10.0.0.5" || bindings[0].MAC != "aa:bb:cc:dd:ee:ff" {
		t.Fatalf("binding 0: %+v", bindings[0])
	}
}
