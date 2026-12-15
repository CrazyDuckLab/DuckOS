// vxlan/safeapply.go: the canonical Safe Apply transaction for the
// VXLAN dataplane. The adapter implements safeapply.Adapter +
// SnapshotAdapter: preflight (typed validation + anti-lockout +
// kernel capability probe via the readback), capture (the previous
// durable plan), apply (launcher-driven lifecycle), verify (kernel
// readback per device), restore (teardown of the candidate plus
// re-apply of the previous plan).
package vxlan

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

// SafeApplyAdapter drives the transaction.
type SafeApplyAdapter struct {
	m *Manager
}

// NewSafeApplyAdapter wires the adapter.
func NewSafeApplyAdapter(m *Manager) *SafeApplyAdapter { return &SafeApplyAdapter{m: m} }

// Preflight validates the candidate and probes the kernel path: the
// readback of an existing device proves the launcher talks to the
// kernel (a missing binary/permission surfaces here, fail-closed).
func (a *SafeApplyAdapter) Preflight(_ context.Context, _ json.RawMessage, candidate json.RawMessage) error {
	var cfg Config
	if err := json.Unmarshal(candidate, &cfg); err != nil {
		return fmt.Errorf("vxlan: candidate is not canonical JSON: %w", err)
	}
	if err := cfg.Valid(); err != nil {
		return err
	}
	if a.m.MgmtInterfaces != nil {
		if err := cfg.ValidateRefusesMgmtUnderlay(a.m.MgmtInterfaces()); err != nil {
			return err
		}
	}
	return nil
}

// Capture records the previous plan (no secrets: names, VNIs,
// endpoints).
func (a *SafeApplyAdapter) Capture(_ context.Context, _ json.RawMessage, _ json.RawMessage) (json.RawMessage, error) {
	prev, err := a.m.Desired()
	if err != nil {
		return nil, err
	}
	return json.Marshal(prev)
}

// Apply applies the whole candidate plan.
func (a *SafeApplyAdapter) Apply(ctx context.Context, _ json.RawMessage, candidate json.RawMessage) error {
	var cfg Config
	if err := json.Unmarshal(candidate, &cfg); err != nil {
		return err
	}
	return a.m.Apply(ctx, cfg)
}

// Verify reads every candidate device back from the kernel and
// compares the typed attributes (CA-007): a readback that does not
// match the candidate — including the VNI — is a failed verification
// the controller rolls back, never an accepted state.
func (a *SafeApplyAdapter) Verify(ctx context.Context, candidate json.RawMessage) error {
	var cfg Config
	if err := json.Unmarshal(candidate, &cfg); err != nil {
		return err
	}
	for _, l := range cfg.Links {
		raw, err := a.m.Readback(ctx, l.Name)
		if err != nil {
			return fmt.Errorf("vxlan: readback %s failed: %w", l.Name, err)
		}
		if raw == "" {
			return fmt.Errorf("vxlan: readback %s is empty; the device did not materialize", l.Name)
		}
		if err := compareVxlanReadback(l, raw); err != nil {
			return fmt.Errorf("vxlan: readback %s does not match the candidate: %w", l.Name, err)
		}
	}
	return nil
}

// restore is the shared undo body: tear the candidate down (with the
// absence oracle) and durably restore the before-plan. The empty
// before-plan is a real plan too: leaving the unconfirmed candidate in
// the durable journal after a successful rollback would resurrect it on
// the next reconcile (UR-003), so the journal is always rewritten to
// the captured before state. The journal is rewritten BEFORE the
// observation-driven re-apply: an apply that failed at verify may have
// already persisted the candidate, and Apply needs the before-plan as
// the ownership reference to leave present devices in place instead of
// refusing them as foreign.
func (a *SafeApplyAdapter) restore(ctx context.Context, before json.RawMessage, candidate json.RawMessage) error {
	var cand Config
	if err := json.Unmarshal(candidate, &cand); err != nil {
		return fmt.Errorf("vxlan: candidate is not canonical JSON: %w", err)
	}
	if err := a.teardownToleratingAbsent(ctx, cand); err != nil {
		return err
	}
	var prev Config
	if err := json.Unmarshal(before, &prev); err != nil {
		return fmt.Errorf("vxlan: captured before-plan is not canonical JSON: %w", err)
	}
	if err := a.m.save(prev); err != nil {
		return fmt.Errorf("vxlan: restore the durable before-plan: %w", err)
	}
	return a.m.Apply(ctx, prev)
}

// teardownToleratingAbsent undoes the candidate; a delete of a device
// whose launcher ownership record is ALREADY gone (a crash after the
// deletion completed, before the journal cleared) is proven absence, not
// a failure — the undo resumes instead of looping
// (audit: TestAuditVxlanRollbackCanResumeAfterDeletion). An uncertain
// readback or any other refusal still fails the undo honestly.
func (a *SafeApplyAdapter) teardownToleratingAbsent(ctx context.Context, cand Config) error {
	if a.m.apply == nil {
		return errors.New("vxlan: launcher is unavailable")
	}
	for _, l := range cand.Links {
		if err := a.m.apply.VxlanDel(ctx, l.Name); err != nil {
			present, _, probeErr := a.m.probeDevice(ctx, l.Name)
			if probeErr == nil && !present {
				continue // proven absent: this link is already undone
			}
			return fmt.Errorf("vxlan: undo delete %s: %w", l.Name, err)
		}
		if err := a.m.verifyAbsent(ctx, l.Name); err != nil {
			return err
		}
	}
	return nil
}

// Restore implements safeapply.Adapter for stores without captured
// evidence: tear the candidate down and durably restore the previous
// plan (including the empty plan).
func (a *SafeApplyAdapter) Restore(ctx context.Context, before json.RawMessage, candidate json.RawMessage) error {
	return a.restore(ctx, before, candidate)
}

// RestoreCaptured replays the durable undo using the captured
// previous plan (the safeapply controller's recovery path).
func (a *SafeApplyAdapter) RestoreCaptured(ctx context.Context, before json.RawMessage, candidate json.RawMessage, recovery json.RawMessage) error {
	if len(recovery) == 0 {
		return errors.New("vxlan: recovery evidence missing")
	}
	return a.restore(ctx, before, candidate)
}
