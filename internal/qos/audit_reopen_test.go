//go:build linux

package qos

import (
	"context"
	"errors"
	"testing"
)

func TestAuditReopenedFirstPendingCanRollBack(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	f := &ownedFake{}
	runner, err := OpenOwnedRunner(dir, f)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = runner.Apply(ctx, ownedPlan()); err != nil {
		t.Fatal(err)
	}
	if err = runner.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenOwnedRunner(dir, f)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	controller, err := NewController(reopened)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = controller.Rollback(ctx); err != nil {
		t.Fatalf("rollback of first pending after reopen: %v", err)
	}
	state, err := reopened.State(ctx)
	if err != nil || state.AwaitingConfirm || state.HasShapers != 0 {
		t.Fatalf("state after rollback: %+v, err=%v", state, err)
	}
}

func TestAuditReopenMismatchReportsRecovery(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	f := &ownedFake{}
	runner, err := OpenOwnedRunner(dir, f)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = runner.Apply(ctx, ownedPlan()); err != nil {
		t.Fatal(err)
	}
	if err = runner.Close(); err != nil {
		t.Fatal(err)
	}
	// Model an interface that lost its qdisc while the service was down.
	reopened, err := OpenOwnedRunner(dir, &ownedFake{})
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	state, err := reopened.State(ctx)
	if !errors.Is(err, ErrRecoveryRequired) || state.AwaitingConfirm {
		t.Fatalf("expected recovery_required without confirmable pending, state=%+v err=%v", state, err)
	}
}

func TestAuditReopenedEmptyTargetCommitsAsEmpty(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	f := &ownedFake{}
	runner, err := OpenOwnedRunner(dir, f)
	if err != nil {
		t.Fatal(err)
	}
	baseline := ownedPlan()
	if _, err = runner.Apply(ctx, baseline); err != nil {
		t.Fatal(err)
	}
	if _, err = runner.Confirm(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err = runner.Apply(ctx, Plan{SchemaVersion: baseline.SchemaVersion}); err != nil {
		t.Fatal(err)
	}
	if err = runner.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenOwnedRunner(dir, f)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	controller, err := NewController(reopened)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = controller.Confirm(ctx); err != nil {
		t.Fatal(err)
	}
	durable, _ := reopened.Plans()
	if len(durable.Steps) != 0 || len(controller.Current().Steps) != 0 {
		t.Fatalf("cleared schedule should be empty: durable steps=%d, controller steps=%d", len(durable.Steps), len(controller.Current().Steps))
	}
}
