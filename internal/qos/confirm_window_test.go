//go:build linux

package qos

import (
	"context"
	"errors"
	"testing"
	"time"
)

// F2 regressions: the Safe Apply commit-confirmed contract for QoS.
// The apply's effects are live but the durable commit waits for the
// operator's explicit confirmation inside the window; a new apply while
// awaiting confirmation is refused; an expired window rolls the touched
// links back to their before-images; a confirm promotes the plan
// durably.

func TestQoSConfirmCommitsAwaitingPlan(t *testing.T) {
	SetConfirmWindow(2 * time.Minute)
	t.Cleanup(func() { SetConfirmWindow(5 * time.Minute) })
	f := &ownedFake{}
	r, err := OpenOwnedRunner(t.TempDir(), f)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	plan := ownedPlan()
	out, err := r.Apply(context.Background(), plan)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if !out.AwaitingConfirm {
		t.Fatal("the apply outcome must carry awaitingConfirm (never auto-confirmed)")
	}
	// A second apply while awaiting confirmation is refused.
	if _, err := r.Apply(context.Background(), plan); !errors.Is(err, ErrPendingConfirmation) {
		t.Fatalf("a second apply while awaiting confirmation must be refused, got %v", err)
	}
	out, err = r.Confirm(context.Background())
	if err != nil {
		t.Fatalf("confirm: %v", err)
	}
	if out.AwaitingConfirm {
		t.Fatal("a confirmed outcome must not carry awaitingConfirm")
	}
	r.mu.Lock()
	current, pending := r.journal.Current, r.journal.Pending
	r.mu.Unlock()
	if len(current.Steps) != len(plan.Steps) {
		t.Fatalf("current plan not promoted: %+v", current)
	}
	if pending != nil {
		t.Fatal("a confirmed plan must clear the pending record")
	}
	// After the confirm a new apply is admitted again.
	if _, err := r.Apply(context.Background(), plan); err != nil {
		t.Fatalf("apply after confirm: %v", err)
	}
}

func TestQoSExpiredWindowRollsBackTouchedLinks(t *testing.T) {
	SetConfirmWindow(2 * time.Minute)
	t.Cleanup(func() { SetConfirmWindow(5 * time.Minute) })
	f := &ownedFake{}
	r, err := OpenOwnedRunner(t.TempDir(), f)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	plan := ownedPlan()
	if _, err := r.Apply(context.Background(), plan); err != nil {
		t.Fatalf("apply: %v", err)
	}
	// Force the deadline into the past, then any runner entry point
	// (here: State) must roll the touched links back to before-images.
	r.mu.Lock()
	past := time.Now().UTC().Add(-time.Minute)
	r.journal.Pending.ConfirmDeadline = past
	r.mu.Unlock()
	if _, err := r.State(context.Background()); err != nil {
		t.Fatalf("state after expiry: %v", err)
	}
	r.mu.Lock()
	pending, current := r.journal.Pending, r.journal.Current
	r.mu.Unlock()
	if pending != nil {
		t.Fatalf("an expired plan must clear the pending record: %+v", pending)
	}
	if len(current.Steps) != 0 {
		t.Fatalf("an expired plan must not be promoted to Current: %+v", current)
	}
	if f.root != nil {
		t.Fatal("the expired plan's live effects must be removed from the kernel surface")
	}
}

func TestQoSConfirmWithoutPendingIsHonestError(t *testing.T) {
	f := &ownedFake{}
	r, err := OpenOwnedRunner(t.TempDir(), f)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if _, err := r.Confirm(context.Background()); err == nil {
		t.Fatal("confirming without an awaiting plan must be an honest error")
	}
}
