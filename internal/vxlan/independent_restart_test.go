package vxlan

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

func independentRestartConfig() Config {
	return Config{SchemaVersion: 1, Links: []VxlanLink{{Name: "vxlan-a", VNI: 100, Local: "192.0.2.1", Dev: "wan0", MTU: 1450}}}
}

// Cold boot loses the kernel links while the durable plan survives.
func TestIndependentVxlanColdStartRecreatesDesiredDevice(t *testing.T) {
	m, first := newPrivateMgr(t)
	cfg := independentRestartConfig()
	if err := m.Apply(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	if len(first.added) != 1 {
		t.Fatal("fixture did not create device")
	}
	cold := &fakeLauncher{} // no device: VxlanShow returns an explicit absence error
	restarted := NewManager(m.dir, cold)
	restarted.ReconcileOnStart()
	if len(cold.added) != 1 {
		t.Fatalf("cold start did not recreate the durable desired device; add calls=%v", cold.added)
	}
}

type independentDeleteFailure struct {
	*fakeLauncher
	refuse bool
}

func (f *independentDeleteFailure) VxlanDel(ctx context.Context, name string) error {
	if f.refuse {
		return errors.New("synthetic launcher unavailable")
	}
	return f.fakeLauncher.VxlanDel(ctx, name)
}

func TestIndependentVxlanDeleteFailureIsNotSuccess(t *testing.T) {
	m, _ := newPrivateMgr(t)
	f := &independentDeleteFailure{fakeLauncher: &fakeLauncher{}}
	m.apply = f
	m.launcher = f
	cfg := independentRestartConfig()
	if err := m.Apply(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	f.refuse = true
	if err := m.Apply(context.Background(), Config{SchemaVersion: 1}); err == nil {
		t.Fatal("delete failed but Apply returned success and replaced the durable plan with empty")
	}
}

// Undoing the first apply must durably restore the empty before-plan.
func TestIndependentVxlanRollbackClearsDesiredPlan(t *testing.T) {
	for _, captured := range []bool{false, true} {
		t.Run(map[bool]string{false: "restore", true: "restore-captured"}[captured], func(t *testing.T) {
			m, _ := newPrivateMgr(t)
			cfg := independentRestartConfig()
			if err := m.Apply(context.Background(), cfg); err != nil {
				t.Fatal(err)
			}
			before, _ := json.Marshal(Config{SchemaVersion: 1})
			candidate, _ := json.Marshal(cfg)
			a := NewSafeApplyAdapter(m)
			var err error
			if captured {
				err = a.RestoreCaptured(context.Background(), before, candidate, before)
			} else {
				err = a.Restore(context.Background(), before, candidate)
			}
			if err != nil {
				t.Fatal(err)
			}
			got, err := m.Desired()
			if err != nil {
				t.Fatal(err)
			}
			if len(got.Links) != 0 {
				t.Fatalf("rollback returned success but durable desired still has %d unconfirmed links", len(got.Links))
			}
		})
	}
}
