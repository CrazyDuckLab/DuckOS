// cellular/store.go: durable profile-plan persistence with the same
// discipline as the Wi-Fi topology store: atomic tmp+fsync+rename,
// 0600, corrupt files are refused — never silently reset.
package cellular

import (
	"errors"
	"fmt"
	"github.com/CrazyDuckLab/DuckOS/internal/privatefile"
	"os"
)

// StateDir reports whether dir is a safe persistence directory.
func StateDir(dir string) error {
	info, err := os.Lstat(dir)
	if err != nil {
		return fmt.Errorf("cellular: state directory is unavailable: %w", err)
	}
	if !info.IsDir() {
		return errors.New("cellular: state path is not a directory")
	}
	if info.Mode().Perm()&0022 != 0 {
		return errors.New("cellular: state directory is group/world writable")
	}
	return nil
}

// atomicWritePlan writes data through a same-directory temp file with
// fsync + rename + directory fsync. On failure the previous content is
// untouched.
func atomicWritePlan(path string, data []byte) error {
	return privatefile.Write(path, data, MaxProfilesFile)
}
