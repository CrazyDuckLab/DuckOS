package multiwan

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestTopologySnapshotsCannotAlterAcceptedMembers(t *testing.T) {
	e := failoverTopology(t)
	got := e.Topology()
	got.Groups[0].Members[0].Weight = 99
	got.Groups[0].Probes[0].Target = "198.51.100.99"
	fresh := e.Topology()
	if fresh.Groups[0].Members[0].Weight == 99 || fresh.Groups[0].Probes[0].Target == "198.51.100.99" {
		t.Fatal("read-only snapshot altered authoritative topology")
	}
	if err := e.UpdateTopology(fresh); err != nil {
		t.Fatal(err)
	}
	fresh.Groups[0].Members[0].Weight = 88
	if e.Topology().Groups[0].Members[0].Weight == 88 {
		t.Fatal("caller retained accepted topology ownership")
	}
}
func TestFutureProbeIsNotHealthEvidence(t *testing.T) {
	e := failoverTopology(t)
	selections := e.Select(map[string]ProbeResult{"wan-1/10.0.0.1": {Target: "10.0.0.1", Member: "wan-1", Method: HealthMethodICMP, OK: true, At: time.Now().Add(time.Hour)}})
	if selections["wan-group"].Health == "ok" {
		t.Fatal("future observation became healthy")
	}
}

type memberQualificationRunner struct{ primary atomic.Bool }

func (r *memberQualificationRunner) Probe(_ interface{ Done() <-chan struct{} }, p Probe) ProbeResult {
	return ProbeResult{Target: p.Target, Member: p.Member, Method: p.Method, OK: p.Member == "wan-2" || r.primary.Load(), At: time.Now()}
}
func TestSameTargetMembersKeepIndependentHysteresis(t *testing.T) {
	e := failoverTopology(t)
	top := e.Topology()
	top.Groups[0].Probes[1].Target = top.Groups[0].Probes[0].Target
	if err := e.UpdateTopology(top); err != nil {
		t.Fatal(err)
	}
	r := &memberQualificationRunner{}
	r.primary.Store(true)
	m := NewMonitor(e, r, nil)
	m.SetHysteresis(3, 1)
	m.Round(context.Background())
	r.primary.Store(false)
	for i := 0; i < 2; i++ {
		m.Round(context.Background())
		if e.LastSelections()["wan-group"].MemberID != "wan-1" {
			t.Fatal("premature failover")
		}
	}
	m.Round(context.Background())
	if got := e.LastSelections()["wan-group"]; got.MemberID != "wan-2" {
		t.Fatalf("backup success reset primary failure streak: %+v", got)
	}
}
func TestBoundProbeCannotMasqueradeAsMainTableProbe(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "executed")
	binary := filepath.Join(dir, "ping")
	if err := os.WriteFile(binary, []byte("#!/bin/sh\ntouch '"+marker+"'\nprintf 'time=1 ms'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	result := (PingRunner{PingBinary: binary}).Probe(context.Background(), Probe{Target: "192.0.2.1", Member: "wan-1", Method: HealthMethodICMP, Timeout: time.Second})
	if result.OK || result.Error == "" {
		t.Fatal("unbound host probe advertised member reachability")
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("unqualified probe executed in main routing context")
	}
}

func TestProbeEvidenceCannotCrossGroupOrGeneration(t *testing.T) {
	e := failoverTopology(t)
	top := e.Topology()
	other := cloneTopology(top).Groups[0]
	other.ID = "other-group"
	other.Table = 10302
	top.Groups = append(top.Groups, other)
	if err := e.UpdateTopology(top); err != nil {
		t.Fatal(err)
	}
	_, generation := e.snapshot()
	m := top.Groups[0].Probes[0]
	result := ProbeResult{GroupID: "wan-group", Target: m.Target, Member: m.Member, Method: m.Method, OK: true, At: time.Now()}
	e.recordProbe(result, generation)
	if e.LastSelections()["other-group"].Health == "ok" {
		t.Fatal("group borrowed another group's health")
	}
	if err := e.UpdateTopology(top); err != nil {
		t.Fatal(err)
	}
	e.recordProbe(result, generation)
	if len(e.LastSelections()) != 0 {
		t.Fatal("pre-update probe generation revived stale health")
	}
	// Unknown probe records cannot grow the internal result map.
	result.Target = "198.51.100.99"
	e.RecordProbe(result)
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.results) != 0 {
		t.Fatal("unknown probe retained")
	}
}
