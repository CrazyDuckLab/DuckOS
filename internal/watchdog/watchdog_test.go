package watchdog

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

// fakeTarget flips health on demand.
type fakeTarget struct {
	name    string
	failing atomic.Bool
	checks  atomic.Int32
}

func (f *fakeTarget) Name() string { return f.name }
func (f *fakeTarget) Check(ctx context.Context) error {
	f.checks.Add(1)
	if f.failing.Load() {
		return errors.New("injected failure")
	}
	return nil
}

// fakeService is a Restarter whose restarts can heal or keep failing.
type fakeService struct {
	fakeTarget
	restarts    atomic.Int32
	healAfter   int32
	failRestart atomic.Bool
}

func (f *fakeService) Restart(ctx context.Context) error {
	n := f.restarts.Add(1)
	if f.failRestart.Load() {
		return errors.New("restart failed")
	}
	if f.healAfter > 0 && n >= f.healAfter {
		f.failing.Store(false)
	}
	return nil
}

func fastPolicy() Policy {
	return Policy{MaxRestarts: 3, Window: 10 * time.Minute, BackoffBase: 10 * time.Millisecond, BackoffMax: 50 * time.Millisecond}
}

func TestWatchdogRestartsUnhealthyServiceUntilHealthy(t *testing.T) {
	svc := &fakeService{healAfter: 2}
	svc.failing.Store(true)
	w := New(fastPolicy(), 5*time.Millisecond, svc)
	w.now = func() time.Time { return time.Now() }
	// Drive rounds synchronously; backoff delays are tiny.
	for i := 0; i < 40; i++ {
		w.Round(context.Background())
		time.Sleep(6 * time.Millisecond)
	}
	if svc.restarts.Load() != 2 {
		t.Fatalf("service must heal after 2 restarts, got %d", svc.restarts.Load())
	}
	rep := w.Report()
	if rep.SafeMode {
		t.Fatal("recovered service must not latch safe mode")
	}
	if !rep.Targets[0].Healthy {
		t.Fatalf("target must be healthy after heal: %+v", rep.Targets[0])
	}
}

func TestWatchdogBudgetExhaustionLatchesSafeMode(t *testing.T) {
	svc := &fakeService{} // never heals
	svc.failing.Store(true)
	w := New(fastPolicy(), 5*time.Millisecond, svc)
	for i := 0; i < 200; i++ {
		w.Round(context.Background())
		time.Sleep(2 * time.Millisecond)
		if safe, _, _ := w.SafeMode(); safe {
			break
		}
	}
	safe, since, why := w.SafeMode()
	if !safe || since.IsZero() || why == "" {
		t.Fatalf("budget exhaustion must latch safe mode: %v %v %q", safe, since, why)
	}
	// Restarts stop at the budget.
	if got := svc.restarts.Load(); got > 3 {
		t.Fatalf("restarts must stop at the budget, got %d", got)
	}
	// The explicit operator action clears the latch and budgets.
	w.ExitSafeMode()
	if safe, _, _ := w.SafeMode(); safe {
		t.Fatal("ExitSafeMode must clear the latch")
	}
	if rep := w.Report(); rep.Targets[0].Restarts != 0 {
		t.Fatalf("budgets must reset: %+v", rep.Targets[0])
	}
}

func TestWatchdogBackoffBoundsRestarts(t *testing.T) {
	svc := &fakeService{}
	svc.failing.Store(true)
	w := New(fastPolicy(), 5*time.Millisecond, svc)
	// One round triggers the first restart immediately.
	w.Round(context.Background())
	if svc.restarts.Load() != 1 {
		t.Fatalf("first failure must restart immediately, got %d", svc.restarts.Load())
	}
	// The immediate second round must respect the backoff delay.
	w.Round(context.Background())
	if svc.restarts.Load() != 1 {
		t.Fatal("backoff must delay the second restart")
	}
}

func TestWatchdogNonRestarterTargetsNeverRestart(t *testing.T) {
	tgt := &fakeTarget{name: "observe-only"}
	tgt.failing.Store(true)
	w := New(fastPolicy(), 5*time.Millisecond, tgt)
	for i := 0; i < 5; i++ {
		w.Round(context.Background())
	}
	rep := w.Report()
	if rep.SafeMode || rep.Targets[0].Restarts != 0 {
		t.Fatalf("observe-only targets must never restart or latch: %+v", rep.Targets[0])
	}
	if rep.Targets[0].Healthy || rep.Targets[0].LastError == "" {
		t.Fatalf("failure must be visible: %+v", rep.Targets[0])
	}
}
