//go:build linux

package qos

import (
	"bytes"
	"context"
	"testing"
	"time"
)

func TestAuditQoSUndoRunsWhenClientLeaves(t *testing.T) {
	SetConfirmWindow(100 * time.Millisecond)
	t.Cleanup(func() { SetConfirmWindow(5 * time.Minute) })
	f := &ownedFake{}
	r, err := OpenOwnedRunner(t.TempDir(), f)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	ctx := context.Background()
	before, err := f.Observe(ctx, "test0")
	if err != nil {
		t.Fatal(err)
	}
	out, err := r.Apply(ctx, ownedPlan())
	if err != nil || !out.AwaitingConfirm {
		t.Fatalf("apply=%+v err=%v", out, err)
	}
	time.Sleep(time.Until(out.ConfirmDeadline) + 350*time.Millisecond)
	live, err := f.Observe(ctx, "test0")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(live, before) {
		t.Fatalf("expired without client traffic, still live: %s", live)
	}
}

func TestAuditQoSConfirmWindowOutlivesRequest(t *testing.T) {
	f := &ownedFake{}
	r, err := OpenOwnedRunner(t.TempDir(), f)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	out, err := r.Apply(ctx, ownedPlan())
	if err != nil {
		t.Fatal(err)
	}
	if remaining := time.Until(out.ConfirmDeadline); remaining < 4*time.Minute {
		t.Fatalf("configured five-minute confirmation window reduced to %s", remaining)
	}
}

func TestAuditQoSFirstPendingPlanCanRollBack(t *testing.T) {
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
	if _, err := c.Apply(context.Background(), ownedPlan()); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Rollback(context.Background()); err != nil {
		t.Fatalf("explicit rollback of first pending plan: %v", err)
	}
}

func TestAuditQoSRejectedSecondApplyPreservesPending(t *testing.T) {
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
	if _, err := c.Apply(context.Background(), ownedPlan()); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Apply(context.Background(), ownedPlan()); err == nil {
		t.Fatal("second apply should be refused")
	}
	if _, err := c.Confirm(context.Background()); err != nil {
		t.Fatalf("the original pending plan should remain confirmable: %v", err)
	}
}
