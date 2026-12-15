package agent

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/CrazyDuckLab/DuckOS/internal/persist"
	"github.com/CrazyDuckLab/DuckOS/internal/privatefile"
	"github.com/CrazyDuckLab/DuckOS/internal/wan"
)

// UR-005 regressions: the durable success contract. A directory-sync
// failure after the rename is an UNCERTAIN outcome — the operation must
// return an error, latch the store against blind follow-up mutations,
// and only a Reconcile that proves the document reads back may clear
// it. A pre-rename failure is a plain deterministic failure with no
// latch.

func wanStoreFixture(t *testing.T) *WanStore {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return NewWanStore(dir + "/wan-providers.json")
}

func TestWanStoreUncertainDirSyncLatchesUntilReconcile(t *testing.T) {
	s := wanStoreFixture(t)
	defer func(orig func(string, []byte, int) error) { wanStoreWrite = orig }(wanStoreWrite)

	if err := s.Save([]wan.Provider{{ID: "up1", Link: "eth-wan", Mode: wan.ModeDHCP, Enabled: true, MAC: wan.MACConfig{Source: wan.MACSourceHardware}}}); err != nil {
		t.Fatalf("baseline save: %v", err)
	}

	// Uncertain outcome: the rename applied, the directory sync failed.
	dirSyncErr := errors.New("synthetic dirsync failure")
	wanStoreWrite = func(path string, data []byte, limit int) error {
		return errors.Join(persist.ErrUncertain, dirSyncErr)
	}
	if err := s.Save([]wan.Provider{{ID: "up2", Link: "eth-wan", Mode: wan.ModeDHCP, Enabled: true, MAC: wan.MACConfig{Source: wan.MACSourceHardware}}}); !errors.Is(err, persist.ErrUncertain) {
		t.Fatalf("dirsync failure must surface persist.ErrUncertain, got %v", err)
	}
	if s.Uncertain() == nil {
		t.Fatal("the uncertain outcome must latch the store")
	}
	// Blind follow-up mutations are refused.
	if err := s.Save(nil); err == nil || !strings.Contains(err.Error(), "uncertain") {
		t.Fatalf("a latched store must refuse further mutations, got %v", err)
	}
	// Reconcile proves the durable document reads back and clears it.
	if err := s.Reconcile(); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if s.Uncertain() != nil {
		t.Fatal("reconcile must clear the latch")
	}
	// With the I/O fault removed the store works again.
	wanStoreWrite = privatefile.Write
	// And the store works again.
	if err := s.Save([]wan.Provider{{ID: "up3", Link: "eth-wan", Mode: wan.ModeDHCP, Enabled: true, MAC: wan.MACConfig{Source: wan.MACSourceHardware}}}); err != nil {
		t.Fatalf("save after reconcile: %v", err)
	}
}

func TestWanStorePreRenameFailureIsDeterministicNotLatched(t *testing.T) {
	s := wanStoreFixture(t)
	defer func(orig func(string, []byte, int) error) { wanStoreWrite = orig }(wanStoreWrite)

	plainErr := errors.New("synthetic tmp write failure")
	wanStoreWrite = func(path string, data []byte, limit int) error {
		return plainErr
	}
	if err := s.Save(nil); !errors.Is(err, plainErr) {
		t.Fatalf("pre-rename failure must surface plainly, got %v", err)
	}
	if s.Uncertain() != nil {
		t.Fatal("a deterministic failure must not latch the store")
	}
	// The next save works (the old file is untouched, the tmp was cleaned).
	wanStoreWrite = privatefile.Write
	if err := s.Save([]wan.Provider{{ID: "up1", Link: "eth-wan", Mode: wan.ModeDHCP, Enabled: true, MAC: wan.MACConfig{Source: wan.MACSourceHardware}}}); err != nil {
		t.Fatalf("save after deterministic failure: %v", err)
	}
}
