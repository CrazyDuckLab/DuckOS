package network

import (
	"context"
	"errors"
	"testing"
)

// F5: the dnsmasq syntax preflight runs BEFORE any live swap. A
// candidate the daemon's own parser rejects must fail the preflight
// with that refusal; an unwired preflight refuses DNS changes
// fail-closed; a valid candidate is admitted with exactly one
// validation of the NEXT candidate.

func TestManagedRoutingDNSSyntaxPreflightRefusesInvalidCandidate(t *testing.T) {
	a, before, _, _ := managedRoutingFixture(t)
	dir := PrivateTempDir(t)
	d, err := OpenDNSArtifacts(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	refused := errors.New("dnsmasq rejected candidate")
	if err := a.SetDNSSyntaxCheck(func(context.Context, Config) error { return refused }); err != nil {
		t.Fatal(err)
	}
	if err := a.AttachDNSArtifacts(d); err != nil {
		t.Fatal(err)
	}
	if err := a.AttachDNSService(&countingDNSControl{}); err != nil {
		t.Fatal(err)
	}
	pb, err := Render(decodeRaw(t, before))
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Replace(nil, dnsArtifactFiles(pb.DNSMasq)); err != nil {
		t.Fatal(err)
	}
	next := dhcpChangedCandidate(t, before)
	err = a.Preflight(context.Background(), before, next)
	if err == nil || !errors.Is(err, refused) {
		t.Fatalf("the rejected candidate must fail the preflight with the daemon's refusal, got %v", err)
	}
}

func TestManagedRoutingDNSSyntaxPreflightUnwiredRefusesFailClosed(t *testing.T) {
	a, before, _, _ := managedRoutingFixture(t)
	dir := PrivateTempDir(t)
	d, err := OpenDNSArtifacts(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if err := a.AttachDNSArtifacts(d); err != nil {
		t.Fatal(err)
	}
	if err := a.AttachDNSService(&countingDNSControl{}); err != nil {
		t.Fatal(err)
	}
	pb, err := Render(decodeRaw(t, before))
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Replace(nil, dnsArtifactFiles(pb.DNSMasq)); err != nil {
		t.Fatal(err)
	}
	if err := a.Preflight(context.Background(), before, dhcpChangedCandidate(t, before)); err == nil {
		t.Fatal("a DNS change without a wired syntax preflight must be refused")
	}
}

func TestManagedRoutingDNSSyntaxPreflightAcceptsValidCandidate(t *testing.T) {
	a, before, _, _ := managedRoutingFixture(t)
	dir := PrivateTempDir(t)
	d, err := OpenDNSArtifacts(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	calls := 0
	if err := a.SetDNSSyntaxCheck(func(_ context.Context, candidate Config) error {
		calls++
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := a.AttachDNSArtifacts(d); err != nil {
		t.Fatal(err)
	}
	if err := a.AttachDNSService(&countingDNSControl{}); err != nil {
		t.Fatal(err)
	}
	pb, err := Render(decodeRaw(t, before))
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Replace(nil, dnsArtifactFiles(pb.DNSMasq)); err != nil {
		t.Fatal(err)
	}
	if err := a.Preflight(context.Background(), before, dhcpChangedCandidate(t, before)); err != nil {
		t.Fatalf("a valid candidate must be admitted, got %v", err)
	}
	if calls != 1 {
		t.Fatalf("the preflight must run exactly once, got %d", calls)
	}
}
