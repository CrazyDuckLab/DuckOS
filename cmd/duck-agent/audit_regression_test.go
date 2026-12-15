package main

import "testing"

// TestAuditUnsafeQoSRuntimeIsGuarded lives in
// audit_regression_linux_test.go: it asserts the Linux production
// wiring (the owned tc runner exists only there).

func TestPrivilegedWGAndXrayRequireIdentityAccess(t *testing.T) {
	if host, err := enableWireguardService(t.TempDir(), t.TempDir(), nil, nil); err == nil || host != nil {
		t.Fatalf("wireguard service must fail closed without identity access; host=%v err=%v", host, err)
	}
	if host, err := enableXrayService(t.TempDir(), nil, nil, "", "", ""); err == nil || host != nil {
		t.Fatalf("xray service must fail closed without identity access; host=%v err=%v", host, err)
	}
}

func TestFRRServiceRejectsInvalidProductionPathspace(t *testing.T) {
	if host, err := enableFRRService("", "../bad", t.TempDir(), nil); err == nil || host != nil {
		t.Fatalf("frr service must fail closed on invalid pathspace; host=%v err=%v", host, err)
	}
}
