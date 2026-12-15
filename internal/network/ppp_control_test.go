//go:build linux

// ppp_control_test.go: the production dialer lifecycle contracts —
// systemctl link admission for artifact units, ordered reconcile,
// and the ppp device readback gate.
package network

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func pppTestConfig() Config {
	return Config{
		Version: 1,
		Interfaces: []Interface{
			{ID: "mgmt0", Name: "mgmt0", Role: "lan", Kind: "bridge", MTU: 1500, Management: true, DHCPClient: "none", Addresses: []string{"10.0.0.1/24"}},
			{ID: "mgmtlink", Name: "mgmtlink", Role: "lan", Kind: "physical", Parent: "mgmt0", MTU: 1500, DHCPClient: "none"},
			{ID: "wan0", Name: "wan0", Role: "wan", Kind: "physical", MTU: 1500, DHCPClient: "none",
				PPP: &PPPSettings{Protocol: "pppoe", Username: "user", PasswordRef: `{"id":"ref"}`, Keepalive: 30}},
		},
	}
}

func TestPPPControlReconcileLinksArtifactUnits(t *testing.T) {
	cfg := pppTestConfig()
	plan, err := Render(cfg)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	var calls [][]string
	c := NewSystemdPPPController()
	c.Run = func(_ context.Context, args ...string) error {
		calls = append(calls, args)
		return nil
	}
	c.DevicePresent = func(string) bool { return true }
	if err := c.Reconcile(context.Background(), map[string]string{}, plan.PPP); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	// The unit must be linked from the artifact path, not assumed to
	// live on the default unit search path.
	foundLink := false
	for _, cmd := range calls {
		if cmd[0] == "link" && cmd[1] == "/var/lib/duckos-agent/wan-ppp/duckos-wan-wan0.service" {
			foundLink = true
		}
	}
	if !foundLink {
		t.Fatalf("reconcile must link the artifact unit, calls: %v", calls)
	}
	foundReload := false
	for _, cmd := range calls {
		if cmd[0] == "daemon-reload" {
			foundReload = true
		}
	}
	if !foundReload {
		t.Fatal("reconcile must daemon-reload after linking")
	}
}

func TestPPPControlVerifyRequiresDeviceReadback(t *testing.T) {
	cfg := pppTestConfig()
	plan, err := Render(cfg)
	if err != nil {
		t.Fatal(err)
	}
	c := NewSystemdPPPController()
	c.Run = func(_ context.Context, args ...string) error { return nil }
	c.UnitStatus = func(string) (string, error) { return "active", nil }
	device := PPPDeviceName(cfg.Interfaces[0])
	probes := 0
	c.DevicePresent = func(d string) bool {
		probes++
		return probes >= 3 // appears on the third poll
	}
	c.Timeout = 2 * time.Second
	if err := c.Verify(context.Background(), plan.PPP); err != nil {
		t.Fatalf("verify with eventual device: %v", err)
	}
	if probes < 3 {
		t.Fatalf("verify must poll the device, probes=%d", probes)
	}
	// A device that never appears must fail the verify (the apply
	// then rolls the transaction back).
	c2 := NewSystemdPPPController()
	c2.Run = func(_ context.Context, args ...string) error { return nil }
	c2.UnitStatus = func(string) (string, error) { return "active", nil }
	c2.DevicePresent = func(string) bool { return false }
	c2.Timeout = time.Second
	if err := c2.Verify(context.Background(), plan.PPP); err == nil || !strings.Contains(err.Error(), "did not appear") {
		t.Fatalf("missing device must fail verify, got %v", err)
	}
	_ = device
	_ = errors.New
}

func TestPPPDeviceNameStableAndBounded(t *testing.T) {
	cfg := pppTestConfig()
	n1 := PPPDeviceName(cfg.Interfaces[0])
	n2 := PPPDeviceName(cfg.Interfaces[0])
	if n1 != n2 || len(n1) > 15 || !strings.HasPrefix(n1, "ppp-") {
		t.Fatalf("device name must be stable, bounded and prefixed: %q vs %q", n1, n2)
	}
}
