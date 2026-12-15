package vxlan

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

type forgetfulLauncher struct{ *fakeLauncher }

func (f forgetfulLauncher) VxlanDel(ctx context.Context, name string) error {
	if !f.present[name] {
		return errors.New("launcher ownership record already absent")
	}
	return f.fakeLauncher.VxlanDel(ctx, name)
}

func TestAuditVxlanRollbackCanResumeAfterDeletion(t *testing.T) {
	m, f := newPrivateMgr(t)
	launcher := forgetfulLauncher{f}
	m.launcher, m.apply = launcher, launcher
	cfg := independentRestartConfig()
	ctx := context.Background()
	if err := m.Apply(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	// Model a crash after successful deletion and launcher ownership cleanup.
	if err := launcher.VxlanDel(ctx, cfg.Links[0].Name); err != nil {
		t.Fatal(err)
	}
	before, _ := json.Marshal(Config{SchemaVersion: 1})
	candidate, _ := json.Marshal(cfg)
	if err := NewSafeApplyAdapter(m).RestoreCaptured(ctx, before, candidate, before); err != nil {
		t.Fatalf("restoring from a proven-absent candidate: %v", err)
	}
}
