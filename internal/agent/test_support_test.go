// test_support_test.go: shared in-package test doubles used by both
// Linux-tagged and platform-neutral tests. They are pure fakes — no
// kernel behaviour is claimed verified through them.
package agent

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/CrazyDuckLab/DuckOS/internal/identity"
)

type acceptAccess struct{}

func (acceptAccess) Authorize(string, identity.Permission) (identity.User, error) {
	return identity.User{}, nil
}

// fakeFwLauncher emulates the privileged nft launcher: validation
// always passes, apply records the batch into the stage file the
// readback seam reads back, and reads return a minimal owned-table
// JSON. Kernel behaviour itself is NOT claimed verified here —
// live qualification runs against the real launcher and kernel
// (fw_live_test.go).
type fakeFwLauncher struct{ stageDir string }

func (f fakeFwLauncher) Available() bool { return true }

func (f fakeFwLauncher) Check([]byte) error     { return nil }
func (f fakeFwLauncher) CheckJSON([]byte) error { return nil }

func (f fakeFwLauncher) Apply(batch []byte) error {
	return os.WriteFile(filepath.Join(f.stageDir, "duckos-fw.batch.nft"), batch, 0o600)
}
func (f fakeFwLauncher) ApplyJSON(batch []byte) error { return f.Apply(batch) }

func (f fakeFwLauncher) ListTableJSON(_, _ string) ([]byte, error) {
	return []byte(`{"nftables":[{"metainfo":{}},{"rule":{}}]}`), nil
}
func (f fakeFwLauncher) ListRulesetJSON() ([]byte, error) {
	return []byte(`{"nftables":[]}`), nil
}

// fakeUPnPAccess grants exactly one permission; every other
// permission is refused.
type fakeUPnPAccess struct {
	grant identity.Permission
}

func (f *fakeUPnPAccess) Authorize(_ string, p identity.Permission) (identity.User, error) {
	if p == f.grant {
		return identity.User{}, nil
	}
	return identity.User{}, errors.New("forbidden")
}
