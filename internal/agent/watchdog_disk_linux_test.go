//go:build linux

package agent

import (
	"context"
	"testing"
)

// TestDiskTargetObservesRealStateDir asserts real filesystem
// free-space observation (statfs), which exists only on Linux; on
// other hosts DiskTarget refuses honestly and there is nothing to
// observe.
func TestDiskTargetObservesRealStateDir(t *testing.T) {
	d := DiskTarget{dir: t.TempDir()}
	if err := d.Check(context.Background()); err != nil {
		t.Fatalf("fresh temp dir must pass the free-space floor: %v", err)
	}
	d = DiskTarget{dir: "/nonexistent-watchdog-dir"}
	if err := d.Check(context.Background()); err == nil {
		t.Fatal("missing state dir must fail")
	}
}
