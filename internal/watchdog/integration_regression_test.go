package watchdog

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type reservedRestart struct {
	*fakeService
	dir string
	t   *testing.T
}

func (r *reservedRestart) Restart(ctx context.Context) error {
	st, err := LoadState(r.dir)
	if err != nil || len(st.Budgets[r.Name()].Restarts) != 1 {
		r.t.Errorf("restart executed without durable budget reservation: state=%+v err=%v", st, err)
	}
	return r.fakeService.Restart(ctx)
}
func TestRestartBudgetReservedBeforeSideEffect(t *testing.T) {
	dir := privateTestDir(t)
	svc := &reservedRestart{dyingService(), dir, t}
	w := NewDurable(durPolicy(), time.Second, dir, svc)
	w.Round(context.Background())
}
func TestStorageFailurePreventsRestartAndSafeModeExit(t *testing.T) {
	dir := privateTestDir(t)
	svc := dyingService()
	w := NewDurable(durPolicy(), time.Second, dir, svc)
	if err := os.Mkdir(StatePath(dir), 0700); err != nil {
		t.Fatal(err)
	}
	w.Round(context.Background())
	if svc.restarts.Load() != 0 {
		t.Fatal("restart must not execute without durable budget")
	}
	if safe, _, _ := w.SafeMode(); !safe {
		t.Fatal("storage failure must latch safe mode")
	}
	w.ExitSafeMode()
	if safe, _, _ := w.SafeMode(); !safe {
		t.Fatal("failed exit persistence must keep latch")
	}
}
func TestUnreadableStateFailsClosed(t *testing.T) {
	dir := privateTestDir(t)
	if err := os.Mkdir(StatePath(dir), 0700); err != nil {
		t.Fatal(err)
	}
	w := NewDurable(durPolicy(), time.Second, dir, dyingService())
	if safe, _, _ := w.SafeMode(); !safe {
		t.Fatal("unreadable state must fail closed")
	}
}
func TestStateRejectsTrailingJSONAndSymlink(t *testing.T) {
	for _, tc := range []string{"trailing", "symlink"} {
		t.Run(tc, func(t *testing.T) {
			dir := privateTestDir(t)
			raw := []byte(`{"schemaVersion":"1","safeMode":false,"budgets":{},"savedAt":1}`)
			if tc == "trailing" {
				raw = append(raw, []byte(` {"safeMode":true}`)...)
				if err := os.WriteFile(StatePath(dir), raw, 0600); err != nil {
					t.Fatal(err)
				}
			} else {
				target := filepath.Join(privateTestDir(t), "foreign")
				if err := os.WriteFile(target, raw, 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, StatePath(dir)); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := LoadState(dir); err == nil {
				t.Fatal("unsafe document accepted")
			}
		})
	}
}
