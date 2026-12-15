//go:build linux

package qos

import (
	"context"
	"testing"
	"time"
)

func TestAuditControllerAcceptsApplyAfterExpiry(t *testing.T) {
	SetConfirmWindow(80 * time.Millisecond)
	t.Cleanup(func() { SetConfirmWindow(5 * time.Minute) })
	f := &ownedFake{}
	r, err := OpenOwnedRunner(t.TempDir(), f)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	c, err := NewController(r)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	first, err := c.Apply(ctx, ownedPlan())
	if err != nil {
		t.Fatal(err)
	}
	limit := time.Now().Add(3 * time.Second)
	for {
		r.mu.Lock()
		expired := r.journal.Pending == nil
		r.mu.Unlock()
		if expired {
			break
		}
		if time.Now().After(limit) {
			t.Fatalf("runner never expired first pending (deadline %v)", first.ConfirmDeadline)
		}
		time.Sleep(10 * time.Millisecond)
	}
	second, err := c.Apply(ctx, ownedPlan())
	if err != nil || !second.AwaitingConfirm {
		t.Fatalf("apply after completed expiry: awaiting=%v error=%v", second.AwaitingConfirm, err)
	}
}

func TestAuditControllerTracksConfirmAfterReopen(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	f := &ownedFake{}
	r, err := OpenOwnedRunner(dir, f)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Apply(ctx, ownedPlan()); err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenOwnedRunner(dir, f)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	c, err := NewController(reopened)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Confirm(ctx); err != nil {
		t.Fatal(err)
	}
	committed, _ := reopened.Plans()
	if len(committed.Steps) == 0 || len(c.Current().Steps) != len(committed.Steps) {
		t.Fatalf("committed steps diverge after confirmed restart: runner=%d controller=%d", len(committed.Steps), len(c.Current().Steps))
	}
}
