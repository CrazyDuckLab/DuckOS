package privatefile

import (
	"os"
	"testing"
)

// Store fixtures use the same private directory permissions as installation.
// Go testing.TempDir may inherit a writable group under the Linux lab umask.
func privateTestDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	return dir
}
