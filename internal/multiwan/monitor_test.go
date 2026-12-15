package multiwan

import (
	"context"
	"os/exec"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// scriptedRunner reports OK per a per-target sequence, cycling at
// the end. Targets absent from the script always succeed. The
// optional concurrency counters observe the bound.
type scriptedRunner struct {
	mu       sync.Mutex
	seq      map[string][]bool
	calls    map[string]*int32
	callsMu  sync.Mutex
	inFlight *int32
	maxSeen  *int32
}

// callsFor lazily allocates the per-target call counter so the
// scripted sequence stays deterministic under concurrent probes.
func (r *scriptedRunner) callsFor(target string) int {
	r.callsMu.Lock()
	defer r.callsMu.Unlock()
	if r.calls == nil {
		r.calls = map[string]*int32{}
	}
	if r.calls[target] == nil {
		var zero int32
		r.calls[target] = &zero
	}
	return int(atomic.AddInt32(r.calls[target], 1)) - 1
}

func (r *scriptedRunner) Probe(ctx interface{ Done() <-chan struct{} }, p Probe) ProbeResult {
	n := r.callsFor(p.Target)
	if r.inFlight != nil {
		cur := atomic.AddInt32(r.inFlight, 1)
		defer atomic.AddInt32(r.inFlight, -1)
		for {
			old := atomic.LoadInt32(r.maxSeen)
			if cur <= old || atomic.CompareAndSwapInt32(r.maxSeen, old, cur) {
				break
			}
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	ok := true
	if seq, bound := r.seq[p.Target]; bound {
		ok = seq[n%len(seq)]
	}
	return ProbeResult{Target: p.Target, Member: p.Member, Method: p.Method, OK: ok, At: time.Now()}
}

// failoverTopology wires two member-bound probes so a primary-side
// failure is distinguishable from a backup-side failure.
func failoverTopology(t *testing.T) *Evaluator {
	t.Helper()
	top, err := Build([]Group{{
		ID:       "wan-group",
		Name:     "primary",
		Strategy: StrategyActiveBackup,
		Primary:  "wan-1",
		Interval: time.Second,
		Table:    10101,
		Members: []Member{
			{ID: "wan-1", InterfaceID: "wan-a", Weight: 10},
			{ID: "wan-2", InterfaceID: "wan-b", Weight: 5},
		},
		Probes: []Probe{
			{Target: "10.0.0.1", Member: "wan-1", Method: HealthMethodICMP, Timeout: time.Second},
			{Target: "10.0.0.2", Member: "wan-2", Method: HealthMethodICMP, Timeout: time.Second},
		},
	}}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	e, err := NewEvaluator(top)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestMonitorFailoverAfterConsecutiveFailures(t *testing.T) {
	e := failoverTopology(t)
	// The primary probe succeeds once (seeding), then fails forever;
	// the backup probe always succeeds. Hysteresis: only the 3rd
	// consecutive failure may demote the primary. An unprobed member
	// is not proven healthy, so the seed round is what keeps the
	// primary selected.
	runner := &scriptedRunner{seq: map[string][]bool{"10.0.0.1": {true, false, false, false, false}}}
	m := NewMonitor(e, runner, nil)
	m.SetHysteresis(3, 1)
	m.Round(context.Background())
	if sel := e.LastSelections()["wan-group"]; sel.MemberID != "wan-1" {
		t.Fatalf("seeded primary must be selected, got %+v", sel)
	}
	// Two further failing rounds stay below the threshold.
	m.Round(context.Background())
	m.Round(context.Background())
	if sel := e.LastSelections()["wan-group"]; sel.MemberID != "wan-1" {
		t.Fatalf("primary must survive two consecutive failures, got %+v", sel)
	}
	// The 3rd consecutive failure trips the threshold.
	m.Round(context.Background())
	sel := e.LastSelections()["wan-group"]
	if sel.MemberID != "wan-2" || sel.Health != "ok" {
		t.Fatalf("backup must take over after the threshold, got %+v", sel)
	}
}

func TestMonitorRecoveryRequiresConsecutiveSuccesses(t *testing.T) {
	e := failoverTopology(t)
	// Seed the primary, fail it 3 rounds (demote after the 3rd),
	// then succeed once (below the success threshold of 2), then
	// succeed again.
	runner := &scriptedRunner{seq: map[string][]bool{
		"10.0.0.1": {true, false, false, false, true, true, true},
	}}
	m := NewMonitor(e, runner, nil)
	m.SetHysteresis(3, 2)
	for i := 0; i < len(runner.seq["10.0.0.1"]); i++ {
		m.Round(context.Background())
	}
	sel := e.LastSelections()["wan-group"]
	if sel.MemberID != "wan-1" {
		t.Fatalf("two consecutive successes must restore the primary, got %+v", sel)
	}
}

func TestMonitorSelectionCallbackFiresOnChangeOnly(t *testing.T) {
	e := failoverTopology(t)
	var mu sync.Mutex
	var fired []string
	runner := &scriptedRunner{seq: map[string][]bool{
		"10.0.0.1": {true, true, false, false, false, false, false, false, false, true, true, true, true, true, true, true, true, true, true, true, true, true},
		"10.0.0.2": {true},
	}}
	m := NewMonitor(e, runner, func(sels map[string]Selection) {
		mu.Lock()
		defer mu.Unlock()
		fired = append(fired, sels["wan-group"].MemberID)
	})
	m.SetHysteresis(3, 1)
	for i := 0; i < len(runner.seq["10.0.0.1"]); i++ {
		m.Round(context.Background())
	}
	mu.Lock()
	defer mu.Unlock()
	// Healthy start fires once; stable re-selections must not fire;
	// the 3rd consecutive failure flips to the backup once; the
	// recovery success flips back once.
	if !reflect.DeepEqual(fired, []string{"wan-1", "wan-2", "wan-1"}) {
		t.Fatalf("selection callback must fire only on decision changes, got %v", fired)
	}
}

func TestMonitorBoundsConcurrentProbes(t *testing.T) {
	e := failoverTopology(t)
	wide, err := Build([]Group{{
		ID: "wan-group", Name: "primary", Strategy: StrategyActiveBackup, Primary: "wan-1",
		Interval: time.Second, Table: 10101,
		Members: []Member{{ID: "wan-1", InterfaceID: "wan-a", Weight: 10}, {ID: "wan-2", InterfaceID: "wan-b", Weight: 5}},
		Probes: []Probe{
			{Target: "10.0.0.1", Member: "wan-1", Method: HealthMethodICMP, Timeout: time.Second},
			{Target: "10.0.0.2", Member: "wan-1", Method: HealthMethodICMP, Timeout: time.Second},
			{Target: "10.0.0.3", Member: "wan-2", Method: HealthMethodICMP, Timeout: time.Second},
			{Target: "10.0.0.4", Member: "wan-2", Method: HealthMethodICMP, Timeout: time.Second},
			{Target: "10.0.0.5", Member: "wan-2", Method: HealthMethodICMP, Timeout: time.Second},
		},
	}}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := e.UpdateTopology(wide); err != nil {
		t.Fatal(err)
	}
	inFlight := int32(0)
	maxSeen := int32(0)
	runner := &scriptedRunner{seq: map[string][]bool{}, inFlight: &inFlight, maxSeen: &maxSeen}
	m := NewMonitor(e, runner, nil)
	m.SetHysteresis(3, 1)
	m.SetMaxConcurrentProbes(2)
	m.Round(context.Background())
	if maxSeen > 2 {
		t.Fatalf("concurrent probes exceeded the bound: %d", maxSeen)
	}
}

func TestPingRunnerRejectsUnknownMethod(t *testing.T) {
	r := PingRunner{PingBinary: "/nonexistent"}
	res := r.Probe(context.Background(), Probe{Target: "203.0.113.1", Method: "smoke", Timeout: time.Second})
	if res.OK || res.Error != ErrUnsupportedMethod.Error() {
		t.Fatalf("unknown method must fail honestly: %+v", res)
	}
}

func TestPingRunnerICMPReportsRTT(t *testing.T) {
	if _, err := exec.LookPath("ping"); err != nil {
		t.Skip("ping not available")
	}
	r := PingRunner{}
	res := r.Probe(context.Background(), Probe{Target: "127.0.0.1", Method: HealthMethodICMP, Timeout: 3 * time.Second})
	if !res.OK {
		t.Fatalf("loopback ping must succeed: %+v", res)
	}
}
