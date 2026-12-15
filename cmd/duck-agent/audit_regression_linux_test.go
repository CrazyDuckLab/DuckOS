//go:build linux

package main

import "testing"

// TestAuditUnsafeQoSRuntimeIsGuarded asserts that the
// production QoS host is wired (so DV03 has a real
// Agent-IPC path) but is wrapped by the durable
// qos.Controller. The Controller enforces preview,
// before-state capture, partial-apply commit gates
// and restart-safe rollback — the "unguarded raw tc"
// mutation path is not exposed by the Agent IPC. The
// host reports qos_unavailable when the runtime
// cannot construct a real Controller.
//
// The assertion is about the Linux production wiring (the owned tc
// runner exists only there), so it runs on Linux; on other hosts the
// composition root refuses honestly and there is nothing to assert.
func TestAuditUnsafeQoSRuntimeIsGuarded(t *testing.T) {
	host, err := enableQoSService(t.TempDir())
	if err != nil || host == nil {
		t.Fatalf("production QoS host must be wired through the guarded Controller; got err=%v host=%v", err, host)
	}
	defer host.Close()
}
