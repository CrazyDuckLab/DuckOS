package wireguard

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/CrazyDuckLab/DuckOS/internal/persist"
	"github.com/CrazyDuckLab/DuckOS/internal/privatefile"
)

// UR-005 regressions for the catalog: an unconfirmable directory sync
// after the rename is an uncertain outcome — the mutation returns an
// error, the in-memory state stays untouched, further blind mutations
// are refused, and only a Reconcile that proves the durable document
// reads back clears the latch.

func TestCatalogUncertainDirSyncLatchesUntilReconcile(t *testing.T) {
	dir := t.TempDir()
	c, err := OpenFileCatalog(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func(orig func(string, []byte, int) error) { catalogWrite = orig }(catalogWrite)

	if err := c.UpsertServer(context.Background(), Server{ID: "srv-a", Name: "a", Interface: "wg-a", ListenPort: 51820, Addresses: []string{"10.0.0.1/24"}}); err != nil {
		t.Fatalf("baseline commit: %v", err)
	}

	dirSyncErr := errors.New("synthetic dirsync failure")
	catalogWrite = func(path string, data []byte, limit int) error {
		return errors.Join(persist.ErrUncertain, dirSyncErr)
	}
	if err := c.UpsertServer(context.Background(), Server{ID: "srv-b", Name: "b", Interface: "wg-b", ListenPort: 51821, Addresses: []string{"10.0.0.2/24"}}); !errors.Is(err, persist.ErrUncertain) {
		t.Fatalf("dirsync failure must surface persist.ErrUncertain, got %v", err)
	}
	if c.Uncertain() == nil {
		t.Fatal("the uncertain outcome must latch the catalog")
	}
	// The in-memory state must not claim the uncertain write succeeded.
	servers, err := c.ListServers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range servers {
		if s.ID == "srv-b" {
			t.Fatal("memory accepted a commit whose durability is unconfirmed")
		}
	}
	// Further blind mutations are refused.
	if err := c.UpsertPeer(context.Background(), Peer{ID: "p1", ServerID: "srv-a", Name: "p", PublicKey: "synthetic-public-key-material-for-latch-test", AllowedIPs: []string{"10.0.0.9/32"}}); err == nil || !strings.Contains(err.Error(), "uncertain") {
		t.Fatalf("a latched catalog must refuse further mutations, got %v", err)
	}
	// Reconcile proves the durable document reads back and clears it.
	if err := c.Reconcile(); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if c.Uncertain() != nil {
		t.Fatal("reconcile must clear the latch")
	}
	// With the I/O fault removed the store works again.
	catalogWrite = privatefile.Write
	if err := c.UpsertServer(context.Background(), Server{ID: "srv-c", Name: "c", Interface: "wg-c", ListenPort: 51822, Addresses: []string{"10.0.0.3/24"}}); err != nil {
		t.Fatalf("commit after reconcile: %v", err)
	}
}

func TestCatalogPreRenameFailureIsDeterministicNotLatched(t *testing.T) {
	dir := t.TempDir()
	c, err := OpenFileCatalog(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func(orig func(string, []byte, int) error) { catalogWrite = orig }(catalogWrite)

	plainErr := errors.New("synthetic tmp write failure")
	catalogWrite = func(path string, data []byte, limit int) error {
		return plainErr
	}
	if err := c.UpsertServer(context.Background(), Server{ID: "srv-x", Name: "x", Interface: "wg-x", ListenPort: 51823, Addresses: []string{"10.0.0.1/24"}}); !errors.Is(err, plainErr) {
		t.Fatalf("pre-rename failure must surface plainly, got %v", err)
	}
	if c.Uncertain() != nil {
		t.Fatal("a deterministic failure must not latch the catalog")
	}
}
