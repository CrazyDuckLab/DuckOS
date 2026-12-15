package wifi

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func validTestAP(id string) AP {
	return AP{
		ID: id, Name: "Lab " + id, SSID: "duck-" + id,
		Band: Band2G, Channel: 6, Security: SecurityWPA2PSK,
		PassphraseRef: "vault://wifi/" + id, Enabled: true,
	}
}

func TestStoreRoundTrip(t *testing.T) {
	dir := privateTestDir(t)
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	top, err := Build([]AP{validTestAP("home"), validTestAP("guest")}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := SaveTopology(dir, top); err != nil {
		t.Fatalf("save: %v", err)
	}
	back, err := LoadTopology(dir)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(back.APs) != 2 || back.APs[0].ID != "guest" || back.APs[1].ID != "home" {
		t.Fatalf("unexpected round trip: %+v", back.APs)
	}
}

func TestStoreMissingFileIsNotExist(t *testing.T) {
	dir := privateTestDir(t)
	_, err := LoadTopology(dir)
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("want os.ErrNotExist, got %v", err)
	}
}

func TestStoreCorruptFileIsRefused(t *testing.T) {
	dir := privateTestDir(t)
	path := TopologyPath(dir)
	if err := os.WriteFile(path, []byte("{\"schemaVersion\":\"1\",\"aps\":[{\"id\":123}]}"), 0600); err != nil {
		t.Fatal(err)
	}
	_, err := LoadTopology(dir)
	if !errors.Is(err, ErrTopologyCorrupt) {
		t.Fatalf("want ErrTopologyCorrupt, got %v", err)
	}
	// A truncated file must not be silently adopted either.
	if err := os.WriteFile(path, []byte("{\"schemaVersion\":\"1\""), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadTopology(dir); !errors.Is(err, ErrTopologyCorrupt) {
		t.Fatalf("truncated: want ErrTopologyCorrupt, got %v", err)
	}
}

func TestStoreFailsClosedOnUnsafeDir(t *testing.T) {
	dir := privateTestDir(t)
	if err := os.Chmod(dir, 0777); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0700)
	top, _ := Build([]AP{validTestAP("home")}, time.Now())
	if err := SaveTopology(dir, top); err == nil {
		t.Fatal("save into group/world writable dir must fail")
	}
}

func TestStoreAtomicWriteLeavesNoTemp(t *testing.T) {
	dir := privateTestDir(t)
	top, _ := Build([]AP{validTestAP("home")}, time.Now())
	for i := 0; i < 3; i++ {
		if err := SaveTopology(dir, top); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if filepath.Base(TopologyFileName) != e.Name() {
			t.Fatalf("unexpected leftover entry %q", e.Name())
		}
	}
	info, err := os.Stat(TopologyPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("persisted file mode is %v, want 0600", info.Mode().Perm())
	}
}

func TestSaveCannotEraseCorruptPlan(t *testing.T) {
	dir := privateTestDir(t)
	bad := []byte("{broken")
	if err := os.WriteFile(TopologyPath(dir), bad, 0600); err != nil {
		t.Fatal(err)
	}
	if err := SaveTopology(dir, Topology{SchemaVersion: SchemaVersion}); err == nil {
		t.Fatal("corrupt evidence overwritten")
	}
	raw, _ := os.ReadFile(TopologyPath(dir))
	if string(raw) != string(bad) {
		t.Fatal("corrupt file changed")
	}
}

func TestTopologyRejectsTrailingDocument(t *testing.T) {
	if _, err := ParseTopology([]byte(`{"schemaVersion":"1","aps":[],"generated":0} {"aps":[]}`)); err == nil {
		t.Fatal("trailing document accepted")
	}
}
