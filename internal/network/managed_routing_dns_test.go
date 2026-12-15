package network

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/safeapply"
	"github.com/CrazyDuckLab/DuckOS/internal/state"
)

// countingDNSControl records RestartAfterConfigSwap invocations and can
// be made to fail so the apply path must surface the convergence error.
type countingDNSControl struct {
	calls int
	fail  bool
}

func (c *countingDNSControl) RestartAfterConfigSwap(ctx context.Context, serve bool) error {
	if c.fail {
		return errors.New("injected convergence failure")
	}
	c.calls++
	return nil
}

// dhcpChangedCandidate returns a candidate whose only delta is the
// DHCP lease duration of the LAN scope. The lease duration renders
// into the dnsmasq dhcp-range, so the DNSMasq plan differs from the
// baseline while every networkd artifact body stays identical.
func dhcpChangedCandidate(t *testing.T, before json.RawMessage) json.RawMessage {
	t.Helper()
	c, err := Decode(before)
	if err != nil {
		t.Fatal(err)
	}
	changed := false
	for i := range c.Interfaces {
		if c.Interfaces[i].DHCPServer != nil {
			c.Interfaces[i].DHCPServer.LeaseSeconds = 1800
			changed = true
		}
	}
	if !changed {
		t.Fatal("fixture has no DHCP scope to mutate")
	}
	raw, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestManagedRoutingRefusesDNSChangeWithoutRuntimeWiring(t *testing.T) {
	a, before, _, _ := managedRoutingFixture(t)
	next := dhcpChangedCandidate(t, before)
	err := a.Preflight(context.Background(), before, next)
	if err == nil || !strings.Contains(err.Error(), "DNS runtime is not wired") {
		t.Fatalf("DNS change must be refused without a wired DNS runtime, got %v", err)
	}
}

func TestManagedRoutingRefusesDNSChangeWithoutServiceConvergence(t *testing.T) {
	a, before, _, _ := managedRoutingFixture(t)
	d, err := OpenDNSArtifacts(PrivateTempDir(t))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if err := a.SetDNSSyntaxCheck(func(context.Context, Config) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if err := a.AttachDNSArtifacts(d); err != nil {
		t.Fatal(err)
	}
	next := dhcpChangedCandidate(t, before)
	err = a.Preflight(context.Background(), before, next)
	if err == nil || !strings.Contains(err.Error(), "DNS runtime is not wired") {
		t.Fatalf("DNS change must be refused without service convergence, got %v", err)
	}
}

func TestManagedRoutingPreflightAcceptsFullyWiredDNSRuntime(t *testing.T) {
	a, before, _, _ := managedRoutingFixture(t)
	dir := PrivateTempDir(t)
	d, err := OpenDNSArtifacts(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	pb, err := Render(decodeRaw(t, before))
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Replace(nil, dnsArtifactFiles(pb.DNSMasq)); err != nil {
		t.Fatal(err)
	}
	if err := a.SetDNSSyntaxCheck(func(context.Context, Config) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if err := a.AttachDNSArtifacts(d); err != nil {
		t.Fatal(err)
	}
	if err := a.AttachDNSService(&countingDNSControl{}); err != nil {
		t.Fatal(err)
	}
	if err := a.Preflight(context.Background(), before, dhcpChangedCandidate(t, before)); err != nil {
		t.Fatalf("wired DNS runtime must admit a DNS change: %v", err)
	}
}

func TestAttachDNSServiceValidation(t *testing.T) {
	a, _, _, _ := managedRoutingFixture(t)
	if err := a.AttachDNSService(nil); err == nil {
		t.Fatal("nil control must be refused")
	}
	if err := a.AttachDNSService(&countingDNSControl{}); err == nil {
		t.Fatal("control without DNS artifacts must be refused")
	}
	d, err := OpenDNSArtifacts(PrivateTempDir(t))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if err := a.SetDNSSyntaxCheck(func(context.Context, Config) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if err := a.AttachDNSArtifacts(d); err != nil {
		t.Fatal(err)
	}
	if err := a.AttachDNSService(&countingDNSControl{}); err != nil {
		t.Fatal(err)
	}
}

func TestManagedRoutingApplyConvergesDNSService(t *testing.T) {
	dnsReadyMarkerPath = t.TempDir() + "/network-ready"
	defer func() { dnsReadyMarkerPath = StandardDNSReadyMarker }()
	a, before, _, _ := managedRoutingFixture(t)
	next := dhcpChangedCandidate(t, before)
	path := t.TempDir()
	if err := os.Chmod(path, 0700); err != nil {
		t.Fatal(err)
	}
	s, err := state.Open(path, before, func(raw json.RawMessage) error { _, err := Decode(raw); return err })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	control := &countingDNSControl{}
	dir := PrivateTempDir(t)
	d, err := OpenDNSArtifacts(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	pb, err := Render(decodeRaw(t, before))
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Replace(nil, dnsArtifactFiles(pb.DNSMasq)); err != nil {
		t.Fatal(err)
	}
	if err := a.SetDNSSyntaxCheck(func(context.Context, Config) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if err := a.AttachDNSArtifacts(d); err != nil {
		t.Fatal(err)
	}
	if err := a.AttachDNSService(control); err != nil {
		t.Fatal(err)
	}
	snapshot, _ := s.Snapshot()
	controller, err := safeapply.Open(s, a)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { controller.Close() })
	tx, err := controller.Apply(snapshot.Current.ID, next, "owner", "DNS upstream change", 2*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if err := controller.Confirm(tx.ID); err != nil {
		t.Fatal(err)
	}
	if control.calls != 1 {
		t.Fatalf("DNS service must converge exactly once per apply, got %d", control.calls)
	}
}

func decodeRaw(t *testing.T, raw json.RawMessage) Config {
	t.Helper()
	c, err := Decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	return c
}
