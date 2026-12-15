package privatefile

import (
	"errors"
	"github.com/CrazyDuckLab/DuckOS/internal/persist"
	"os"
	"path/filepath"
	"testing"
)

func TestPrivateDocumentCommitBoundaries(t *testing.T) {
	dir := privateTestDir(t)
	path := filepath.Join(dir, "state.json")
	if err := Write(path, []byte("old"), 20); err != nil {
		t.Fatal(err)
	}
	err := write(path, []byte("new"), 20, func(string) error { return errors.New("EIO") })
	if !errors.Is(err, persist.ErrUncertain) {
		t.Fatalf("directory sync error must be uncertain: %v", err)
	}
	raw, err := Read(path, 20)
	if err != nil || string(raw) != "new" {
		t.Fatalf("visible new state lost: %q %v", raw, err)
	}
	if err := Write(path, make([]byte, 21), 20); err == nil {
		t.Fatal("oversized write accepted")
	}
	raw, _ = Read(path, 20)
	if string(raw) != "new" {
		t.Fatal("precommit failure changed file")
	}
}
func TestPrivateDocumentRejectsUnsafeReaders(t *testing.T) {
	for _, kind := range []string{"symlink", "hardlink", "world-readable", "oversized", "directory"} {
		t.Run(kind, func(t *testing.T) {
			dir := privateTestDir(t)
			path := filepath.Join(dir, "state")
			target := filepath.Join(dir, "target")
			switch kind {
			case "symlink":
				_ = os.WriteFile(target, []byte("x"), 0600)
				_ = os.Symlink(target, path)
			case "hardlink":
				_ = os.WriteFile(target, []byte("x"), 0600)
				_ = os.Link(target, path)
			case "world-readable":
				_ = os.WriteFile(path, []byte("x"), 0644)
			case "oversized":
				_ = os.WriteFile(path, make([]byte, 11), 0600)
			case "directory":
				_ = os.Mkdir(path, 0700)
			}
			if _, err := Read(path, 10); err == nil {
				t.Fatal("unsafe read accepted")
			}
		})
	}
}
