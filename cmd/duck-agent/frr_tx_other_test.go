//go:build !linux

package main

import "testing"

// requireInitialUserNamespace is the non-Linux counterpart of the
// helper in h10_frr_test.go: the /proc witnessing it performs does
// not exist here, so the guarded tests skip honestly instead of
// reporting a fake pass.
func requireInitialUserNamespace(t *testing.T) {
	t.Helper()
	t.Skip("requires the initial user namespace (Linux); use scripts/check-privileged.sh")
}
