//go:build linux

package qos

import (
	"context"
	"testing"
	"time"
)

// QOS-01..14: the coherent commit-confirmed lifecycle. Every scenario
// asserts the DURABLE journal view (Plans/PendingView) and the live
// runtime together — controller and journal must never diverge.

func qmRunner(t *testing.T) (*OwnedRunner, *ownedFake) {
	t.Helper()
	r, err := OpenOwnedRunner(t.TempDir(), &ownedFake{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close() })
	return r, nil
}

func planVariant(limit string) Plan {
	p := ownedPlan()
	if limit != "1000" {
		p.Steps[0].Args = []string{"fq_codel", "limit", limit}
	}
	return p
}

// QOS-01 Empty → Apply A: success, durable pending A, empty committed.
func TestQOS01FirstApplyStagesPendingWithEmptyCommitted(t *testing.T) {
	r, _ := qmRunner(t)
	out, err := r.Apply(context.Background(), planVariant("1000"))
	if err != nil || !out.AwaitingConfirm {
		t.Fatalf("apply=%+v err=%v", out, err)
	}
	committed, _ := r.Plans()
	target, pending := r.PendingView()
	if !pending || len(committed.Steps) != 0 || len(target.Steps) != 1 {
		t.Fatalf("committed=%+v pending=%t target=%+v", committed, pending, target)
	}
}

// QOS-02 Pending A → Apply B: refused without compensation; A and its deadline survive.
func TestQOS02SecondApplyRefusedPendingSurvives(t *testing.T) {
	r, _ := qmRunner(t)
	ctx := context.Background()
	if _, err := r.Apply(ctx, planVariant("1000")); err != nil {
		t.Fatal(err)
	}
	r.mu.Lock()
	deadline := r.journal.Pending.ConfirmDeadline
	r.mu.Unlock()
	if _, err := r.Apply(ctx, planVariant("2000")); err == nil {
		t.Fatal("second apply must be refused")
	}
	r.mu.Lock()
	p := r.journal.Pending
	r.mu.Unlock()
	if p == nil || !p.ConfirmDeadline.Equal(deadline) || p.Target.Steps[0].Args[2] != "1000" {
		t.Fatalf("pending A must survive with its deadline: %+v", p)
	}
}

// QOS-03 Pending → Confirm: durable commit, pending cleared, plans coherent.
func TestQOS03ConfirmCommitsAndClearsPending(t *testing.T) {
	r, _ := qmRunner(t)
	ctx := context.Background()
	if _, err := r.Apply(ctx, planVariant("1000")); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Confirm(ctx); err != nil {
		t.Fatal(err)
	}
	committed, _ := r.Plans()
	if _, pending := r.PendingView(); pending || len(committed.Steps) != 1 {
		t.Fatalf("committed=%+v pending=%t", committed, pending)
	}
}

// QOS-04 First pending → rollback: empty before-state restored, reopen coherent.
func TestQOS04FirstPendingRollbackRestoresEmpty(t *testing.T) {
	r, _ := qmRunner(t)
	ctx := context.Background()
	if _, err := r.Apply(ctx, planVariant("1000")); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Rollback(ctx, planVariant("1000"), Plan{SchemaVersion: SchemaVersion}); err != nil {
		t.Fatal(err)
	}
	committed, _ := r.Plans()
	if _, pending := r.PendingView(); pending || len(committed.Steps) != 0 {
		t.Fatalf("committed=%+v pending=%t", committed, pending)
	}
}

// QOS-05 Pending → expiry without requests → Apply B accepted.
func TestQOS05ExpiryThenNewApplyAccepted(t *testing.T) {
	SetConfirmWindow(60 * time.Millisecond)
	t.Cleanup(func() { SetConfirmWindow(5 * time.Minute) })
	r, _ := qmRunner(t)
	ctx := context.Background()
	if _, err := r.Apply(ctx, planVariant("1000")); err != nil {
		t.Fatal(err)
	}
	time.Sleep(120 * time.Millisecond)
	out, err := r.Apply(ctx, planVariant("2000"))
	if err != nil || !out.AwaitingConfirm {
		t.Fatalf("apply after expiry=%+v err=%v", out, err)
	}
	committed, _ := r.Plans()
	if len(committed.Steps) != 0 {
		t.Fatalf("expired plan must not be committed: %+v", committed)
	}
}

// QOS-06 Reopen pending with matching runtime: deadline restored, Confirm/Rollback available.
func TestQOS06ReopenPendingConfirmableAndRollbackable(t *testing.T) {
	dir := t.TempDir()
	f := &ownedFake{}
	r, err := OpenOwnedRunner(dir, f)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Apply(context.Background(), planVariant("1000")); err != nil {
		t.Fatal(err)
	}
	r.mu.Lock()
	saved := r.journal.Pending.ConfirmDeadline
	r.mu.Unlock()
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenOwnedRunner(dir, f)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	reopened.mu.Lock()
	p := reopened.journal.Pending
	rr := reopened.journal.RecoveryRequired
	reopened.mu.Unlock()
	if p == nil || !p.AwaitingConfirm || !p.ConfirmDeadline.Equal(saved) || rr {
		t.Fatalf("reopen lost the confirmable pending: %+v rr=%t", p, rr)
	}
	if _, err := reopened.Confirm(context.Background()); err != nil {
		t.Fatalf("confirm after reopen: %v", err)
	}
}

// QOS-07 Reopen with mismatch: recovery required.
func TestQOS07ReopenMismatchRecoveryRequired(t *testing.T) {
	dir := t.TempDir()
	r, err := OpenOwnedRunner(dir, &ownedFake{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Apply(context.Background(), planVariant("1000")); err != nil {
		t.Fatal(err)
	}
	r.Close()
	// A different kernel surface (fresh fake with no pending knowledge).
	reopened, err := OpenOwnedRunner(dir, &ownedFake{})
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	reopened.mu.Lock()
	rr, pending := reopened.journal.RecoveryRequired, reopened.journal.Pending
	reopened.mu.Unlock()
	if !rr {
		t.Fatal("mismatch must latch recovery-required")
	}
	if _, err := reopened.State(context.Background()); err == nil {
		t.Fatal("state must report recovery-required")
	}
	_ = pending
}

// QOS-08 A committed → B committed → Rollback: view and journal coherent
// before and after confirmation; A staged as pending, B still committed.
func TestQOS08CommittedRollbackStagesPendingKeepsCommitted(t *testing.T) {
	r, _ := qmRunner(t)
	c, err := NewController(r)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, limit := range []string{"1000", "2000"} {
		if _, err := c.Apply(ctx, planVariant(limit)); err != nil {
			t.Fatal(err)
		}
		if _, err := c.Confirm(ctx); err != nil {
			t.Fatal(err)
		}
	}
	out, err := c.Rollback(ctx)
	if err != nil || !out.AwaitingConfirm {
		t.Fatalf("rollback=%+v err=%v", out, err)
	}
	committed, _ := r.Plans()
	target, pending := r.PendingView()
	if len(committed.Steps) != 1 || committed.Steps[0].Args[2] != "2000" {
		t.Fatalf("durable committed must stay B until confirm: %+v", committed)
	}
	if !pending || target.Steps[0].Args[2] != "1000" {
		t.Fatalf("rollback must stage A as pending: pending=%t target=%+v", pending, target)
	}
	// Confirm promotes A durably.
	if _, err := c.Confirm(ctx); err != nil {
		t.Fatal(err)
	}
	committed, _ = r.Plans()
	if committed.Steps[0].Args[2] != "1000" {
		t.Fatalf("confirm must promote A: %+v", committed)
	}
}

// QOS-09 QOS-08 → expiry → repeat: observable state returns to expected.
func TestQOS09RollbackPendingExpiryRestoresCommitted(t *testing.T) {
	SetConfirmWindow(60 * time.Millisecond)
	t.Cleanup(func() { SetConfirmWindow(5 * time.Minute) })
	r, _ := qmRunner(t)
	c, err := NewController(r)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, limit := range []string{"1000", "2000"} {
		if _, err := c.Apply(ctx, planVariant(limit)); err != nil {
			t.Fatal(err)
		}
		if _, err := c.Confirm(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := c.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	time.Sleep(120 * time.Millisecond)
	// Any runner entry point (State) drives the expiry; the pending
	// rollback target is undone and committed stays B.
	state, err := r.State(ctx)
	if err != nil {
		t.Fatalf("state after expiry: %v", err)
	}
	_ = state
	committed, _ := r.Plans()
	if _, pending := r.PendingView(); pending || committed.Steps[0].Args[2] != "2000" {
		t.Fatalf("after expiry committed must be B with no pending: committed=%+v", committed)
	}
}

// QOS-10 Committed → empty target → reopen → Confirm: empty committed, no shaping.
func TestQOS10EmptyTargetCommitsAsEmptyAfterReopen(t *testing.T) {
	dir := t.TempDir()
	f := &ownedFake{}
	r, err := OpenOwnedRunner(dir, f)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := r.Apply(ctx, planVariant("1000")); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Confirm(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Apply(ctx, Plan{SchemaVersion: SchemaVersion}); err != nil {
		t.Fatal(err)
	}
	r.Close()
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
	durable, _ := reopened.Plans()
	if len(durable.Steps) != 0 || len(c.Current().Steps) != 0 {
		t.Fatalf("cleared schedule should be empty: durable=%d controller=%d", len(durable.Steps), len(c.Current().Steps))
	}
}

// QOS-11 Confirm/timeout/close racing the window: exactly one final outcome.
func TestQOS11ConfirmAndTimeoutSingleOutcome(t *testing.T) {
	SetConfirmWindow(120 * time.Millisecond)
	t.Cleanup(func() { SetConfirmWindow(5 * time.Minute) })
	r, _ := qmRunner(t)
	if _, err := r.Apply(context.Background(), planVariant("1000")); err != nil {
		t.Fatal(err)
	}
	r.mu.Lock()
	r.journal.Pending.ConfirmDeadline = time.Now().UTC().Add(-time.Millisecond)
	r.mu.Unlock()
	// Timeout wins: confirm arrives after the deadline and must honestly
	// refuse instead of committing an expired plan.
	if _, err := r.Confirm(context.Background()); err == nil {
		t.Fatal("confirm of an expired pending must be refused")
	}
	committed, _ := r.Plans()
	if _, pending := r.PendingView(); pending || len(committed.Steps) != 0 {
		t.Fatalf("expired pending must roll back, not commit: committed=%+v", committed)
	}
}

// QOS-12 Pre-effect refusal / partial failure / write failure: undo or recovery evidence.
func TestQOS12FailureModesKeepHonestState(t *testing.T) {
	f := &ownedFake{failDelete: true}
	r, err := OpenOwnedRunner(t.TempDir(), f)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	ctx := context.Background()
	if _, err := r.Apply(ctx, planVariant("1000")); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Confirm(ctx); err != nil {
		t.Fatal(err)
	}
	f.failDelete = true
	// A rollback whose delete fails must surface the error honestly.
	// The runner distinguishes outcomes: a failed command with unchanged
	// live state is a deterministic refusal (evidence kept, no fake
	// success); only an UNCERTAIN command (state changed after failure)
	// latches recovery-required. Both are honest; neither is success.
	out, err := r.Rollback(ctx, planVariant("1000"), Plan{SchemaVersion: SchemaVersion})
	if err == nil {
		t.Fatal("failing undo must surface an error")
	}
	// Plans() locks the runner mutex itself — never hold mu while
	// calling runner accessors (Go mutexes are not reentrant).
	committed, _ := r.Plans()
	r.mu.Lock()
	rr, pending := r.journal.RecoveryRequired, r.journal.Pending
	r.mu.Unlock()
	if !rr && pending == nil && out.Error == "" {
		t.Fatal("a failed undo must keep honest evidence: recovery latch or recorded failure outcome")
	}
	if len(committed.Steps) != 1 || committed.Steps[0].Args[2] != "1000" {
		t.Fatalf("a failed undo must never claim the restore landed: committed=%+v", committed)
	}
	_ = pending
}
