//go:build linux

package integration

import (
	"os"
	"regexp"
	"testing"
)

// Every mutating packet helper must run in a disposable outer namespace. The
// runner captures its original namespace before unshare; comparing that witness
// and, where readable, host PID 1 prevents accidental root execution on a host.
func requireDisposableNetwork(t *testing.T) {
	t.Helper()
	current, err := os.Readlink("/proc/self/ns/net")
	if err != nil {
		t.Skip("network namespace identity unavailable")
	}
	original := os.Getenv("TASK_HOST_NETNS")
	if !regexp.MustCompile(`^net:\[[0-9]+\]$`).MatchString(original) || original == current {
		t.Skip("disposable outer network namespace is not verified; use scripts/check-linux-isolated.sh")
	}
	if init, err := os.Readlink("/proc/1/ns/net"); err == nil && init == current {
		t.Fatal("refusing packet mutation in PID 1 network namespace")
	}
}
