package watchdog

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// durPolicy: tight budget/window so latch tests stay deterministic.
func durPolicy() Policy {
	return Policy{MaxRestarts: 2, Window: time.Hour, BackoffBase: time.Millisecond, BackoffMax: time.Millisecond}
}

func TestStoreRoundTripAndAtomic(t *testing.T) {
	dir := privateTestDir(t)
	st := DurableState{
		SchemaVersion:  durableSchemaVersion,
		SafeMode:       true,
		SafeModeSince:  time.Now().Unix(),
		SafeModeReason: "budget",
		Budgets:        map[string]BudgetState{"dns": {Restarts: []int64{time.Now().Unix()}}},
	}
	if err := SaveState(dir, st, time.Hour, time.Now()); err != nil {
		t.Fatalf("save: %v", err)
	}
	back, err := LoadState(dir)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if !back.SafeMode || back.SafeModeReason != "budget" || len(back.Budgets["dns"].Restarts) != 1 {
		t.Fatalf("round trip mismatch: %+v", back)
	}
	info, _ := os.Stat(StatePath(dir))
	if info.Mode().Perm() != 0600 {
		t.Fatalf("state file mode %v", info.Mode().Perm())
	}
}

func TestStoreCorruptRefused(t *testing.T) {
	dir := privateTestDir(t)
	if err := os.WriteFile(StatePath(dir), []byte("{\"schemaVersion\":\"1\""), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadState(dir); !errors.Is(err, ErrStateCorrupt) {
		t.Fatalf("want ErrStateCorrupt, got %v", err)
	}
}

func TestStoreMissingIsNotExist(t *testing.T) {
	dir := privateTestDir(t)
	if _, err := LoadState(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("want ErrNotExist, got %v", err)
	}
}

func TestLatchSurvivesRestart(t *testing.T) {
	dir := privateTestDir(t)
	dying := dyingService()
	w1 := NewDurable(durPolicy(), 5*time.Second, dir, dying)
	// Three failing rounds: two restarts spend the budget, the third
	// latches Safe Mode.
	for i := 0; i < 3; i++ {
		w1.Round(context.Background())
		time.Sleep(2 * time.Millisecond)
	}
	if safe, _, _ := w1.SafeMode(); !safe {
		t.Fatal("budget exhaustion must latch safe mode")
	}

	// The agent restarts: a NEW watchdog over the same state dir.
	w2 := NewDurable(durPolicy(), 5*time.Second, dir, dying)
	safe, since, why := w2.SafeMode()
	if !safe {
		t.Fatal("safe mode must survive the process restart")
	}
	if why == "" || since.IsZero() {
		t.Fatalf("latch provenance lost: %q %v", why, since)
	}
	// Restarts stay suspended while latched.
	restartsBefore := w2.status["dns-service"].Restarts
	w2.Round(context.Background())
	if w2.status["dns-service"].Restarts != restartsBefore {
		t.Fatal("latched watchdog must not restart services")
	}
}

func TestCorruptStateFailsClosedAndKeepsEvidence(t *testing.T) {
	dir := privateTestDir(t)
	if err := os.WriteFile(StatePath(dir), []byte("{\"schemaVersion\":\"9\",\"junk\":true}"), 0600); err != nil {
		t.Fatal(err)
	}
	rawBefore, _ := os.ReadFile(StatePath(dir))
	w := NewDurable(durPolicy(), 5*time.Second, dir, dyingService())
	safe, _, why := w.SafeMode()
	if !safe {
		t.Fatal("corrupt durable state must latch safe mode")
	}
	if !strings.Contains(why, "corrupt") {
		t.Fatalf("reason must name the corruption: %q", why)
	}
	rawAfter, _ := os.ReadFile(StatePath(dir))
	if string(rawBefore) != string(rawAfter) {
		t.Fatal("corrupt evidence must not be overwritten by the constructor")
	}
	// Rounds still run checks but never restart while latched.
	w.Round(context.Background())
	if string(rawBefore) != string(rawAfter) {
		t.Fatal("latched corrupt state must stay untouched")
	}
}

func TestExitSafeModeIsDurable(t *testing.T) {
	dir := privateTestDir(t)
	// Pre-latch state on disk.
	st := DurableState{
		SchemaVersion:  durableSchemaVersion,
		SafeMode:       true,
		SafeModeSince:  time.Now().Unix(),
		SafeModeReason: "operator sees this first",
		Budgets:        map[string]BudgetState{},
	}
	if err := SaveState(dir, st, time.Hour, time.Now()); err != nil {
		t.Fatal(err)
	}
	w := NewDurable(durPolicy(), 5*time.Second, dir, &fakeService{fakeTarget: fakeTarget{name: "dns-service"}})
	if safe, _, _ := w.SafeMode(); !safe {
		t.Fatal("pre-latched state must restore")
	}
	w.ExitSafeMode()
	w2 := NewDurable(durPolicy(), 5*time.Second, dir, &fakeService{fakeTarget: fakeTarget{name: "dns-service"}})
	if safe, _, _ := w2.SafeMode(); safe {
		t.Fatal("operator exit must survive a restart")
	}
}

func TestBudgetSurvivesRestart(t *testing.T) {
	dir := privateTestDir(t)
	dying := dyingService()
	w1 := NewDurable(durPolicy(), 5*time.Second, dir, dying)
	// Deterministic clock: every read advances 50ms, so the 1ms test
	// backoff always elapses between synchronous rounds. The property
	// under test is budget persistence, not wall-clock scheduling.
	base := time.Now()
	var steps atomic.Int64
	w1.now = func() time.Time {
		return base.Add(time.Duration(steps.Add(1)) * 50 * time.Millisecond)
	}
	w1.Round(context.Background()) // one restart recorded
	w1.Round(context.Background()) // second restart: budget hit
	if safe, _, _ := w1.SafeMode(); safe {
		t.Fatal("two restarts on a budget of two latch only on the next failure")
	}
	// Restart the process; the third failing round must latch because
	// the budget is already spent.
	w2 := NewDurable(durPolicy(), 5*time.Second, dir, dying)
	w2.Round(context.Background())
	if safe, _, _ := w2.SafeMode(); !safe {
		t.Fatal("spent budget must survive the restart and latch on the next failure")
	}
}

// TestBudgetLatchNotDeferredByBackoff pins the Round ordering: a spent
// budget latches on the next failing round even while a backoff delay
// is still pending, instead of leaving the target neither restarted
// nor reported for the remainder of the backoff window.
func TestBudgetLatchNotDeferredByBackoff(t *testing.T) {
	dir := privateTestDir(t)
	w := NewDurable(durPolicy(), 5*time.Second, dir, dyingService())
	// Seed the in-window history directly: two restarts already spent
	// the budget, and the pending backoff after the last one far
	// exceeds the test's wall clock.
	w.mu.Lock()
	now := w.now()
	w.history["dns-service"] = []time.Time{now.Add(-2 * time.Second), now.Add(-1 * time.Second)}
	w.mu.Unlock()
	w.Round(context.Background())
	if safe, _, why := w.SafeMode(); !safe {
		t.Fatalf("exhausted budget must latch on the next failing round despite pending backoff (why=%q)", why)
	}
}

func TestSaveFailureSurfacesInReport(t *testing.T) {
	// An unwritable directory must not panic the loop; the report
	// carries the bounded persist error instead.
	dir := filepath.Join(privateTestDir(t), "missing-subdir")
	w := NewDurable(durPolicy(), 5*time.Second, dir, dyingService())
	w.Round(context.Background())
	rep := w.Report()
	if rep.PersistError == "" {
		t.Fatal("persist failure must surface in the report")
	}
	if rep.DurableStatePath != StatePath(dir) {
		t.Fatalf("report path = %q", rep.DurableStatePath)
	}
}

// dyingService is a restart target that keeps failing.
func dyingService() *fakeService {
	svc := &fakeService{fakeTarget: fakeTarget{name: "dns-service"}}
	svc.failing.Store(true)
	svc.failRestart.Store(true)
	return svc
}
