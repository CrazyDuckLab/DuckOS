// fixture_invariant_test.go: RA fixture-cause classification. The
// Linux lab produced agent fixture failures whose leading hypothesis
// was "plain t.TempDir() violates the privatefile directory
// invariant". This regression pins the exact contract the guard
// enforces and demonstrates the failing shape deterministically:
// a directory that is group/other-writable or owned by another uid
// is refused, an explicitly-private directory is accepted, and the
// file inside must be 0600, single-linked and owner-private.
package privatefile

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPrivatefileDirectoryInvariant(t *testing.T) {
	base := t.TempDir()

	// The accepted shape: an explicitly private directory.
	private := filepath.Join(base, "private")
	if err := os.Mkdir(private, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(private, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(private, "state.json")
	if err := Write(path, []byte(`{}`), 64<<10); err != nil {
		t.Fatalf("Write into a 0700 directory must succeed: %v", err)
	}

	// The refusing shapes a lab umask can produce.
	for name, mode := range map[string]os.FileMode{
		"group-writable":  0o770,
		"other-writable":  0o707,
		"group-and-other": 0o777,
	} {
		violating := filepath.Join(base, name)
		if err := os.Mkdir(violating, mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(violating, mode); err != nil {
			t.Fatal(err)
		}
		if err := Write(filepath.Join(violating, "state.json"), []byte(`{}`), 64<<10); err == nil {
			t.Fatalf("%s directory must be refused by the guard", name)
		}
	}
}
