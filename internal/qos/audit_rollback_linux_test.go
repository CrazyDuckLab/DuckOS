//go:build linux

package qos

import (
	"context"
	"reflect"
	"testing"
)

func TestAuditOwnedRollbackAwaitingConfirmPreservesCommittedView(t *testing.T) {
	ctx := context.Background()
	r, err := OpenOwnedRunner(t.TempDir(), &ownedFake{})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	c, err := NewController(r)
	if err != nil {
		t.Fatal(err)
	}
	first := ownedPlan()
	second := ownedPlan()
	second.Steps[0].Args = []string{"fq_codel", "limit", "2000"}
	for _, p := range []Plan{first, second} {
		out, err := c.Apply(ctx, p)
		if err != nil || !out.AwaitingConfirm {
			t.Fatalf("apply=%+v err=%v", out, err)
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
	if !pending || !reflect.DeepEqual(target, first) || !reflect.DeepEqual(committed, second) {
		t.Fatal("expected first plan staged and second plan still committed")
	}
	if !reflect.DeepEqual(c.Current(), committed) {
		t.Fatalf("controller current=%v; journal committed=%v", c.Current().Steps[0].Args, committed.Steps[0].Args)
	}
}
