// inventory_apiowned_test.go: the API-owned domain boundary (F-4).
//
// The zero-capability agent cannot read the API service's private
// state (/var/lib/duckos/*, duckos-owned 0600 files) — a permission
// failure there previously aborted the whole export
// (backup_inventory_failed: open /var/lib/duckos/config: permission
// denied, live witness on duck-lab-b). An APIOwned domain's
// permission failure is now an honest exclusion note: the export
// proceeds with the agent-readable domains and the status names
// exactly what is not covered.
package backup

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCollectInventorySkipsUnreadableAPIOwnedDomain(t *testing.T) {
	root := t.TempDir()
	private := filepath.Join(root, "config")
	if err := os.Mkdir(private, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(private, "state.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	agentOwned := filepath.Join(root, "network")
	if err := os.Mkdir(agentOwned, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(agentOwned, "state.json"), []byte(`{"version":1}`), 0o644); err != nil {
		t.Fatal(err)
	}
	domains := []Domain{
		{Name: "network-config", Root: private, Kind: KindNetwork, Required: true, APIOwned: true, Prefix: "network/canonical"},
		{Name: "network-journal", Root: agentOwned, Kind: KindNetwork, Required: true, Prefix: "network/agent"},
	}
	// The test runs unprivileged relative to the fixture owner: make
	// the private dir unreadable for the walker without touching the
	// whole fixture tree.
	if err := os.Chmod(private, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(private, 0o700) })

	if os.Geteuid() == 0 {
		t.Skip("permission semantics need a non-root test runner")
	}
	res, err := CollectInventory(domains, InventoryOptions{})
	if err != nil {
		t.Fatalf("APIOwned permission failure must not abort the export: %v", err)
	}
	foundAgent := false
	for _, e := range res.Entries {
		if contains(e.Path, "network/agent") {
			foundAgent = true
		}
		if contains(e.Path, "network/canonical") {
			t.Fatal("the unreadable API-owned domain must contribute no entries")
		}
	}
	if !foundAgent {
		t.Fatal("the agent-readable domain must still be collected")
	}
	noted := false
	for _, x := range res.Exclusions {
		if x.Path == private && contains(x.Reason, "API-owned") {
			noted = true
		}
	}
	if !noted {
		t.Fatalf("the exclusion note must name the API-owned boundary, exclusions: %+v", res.Exclusions)
	}
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (func() bool {
		for i := 0; i+len(sub) <= len(s); i++ {
			if s[i:i+len(sub)] == sub {
				return true
			}
		}
		return false
	})()
}
