package cellular

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func cellularPrivateDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	return dir
}
func TestProfilePlanSurvivesReopenWithoutActivatingAnything(t *testing.T) {
	dir := cellularPrivateDir(t)
	plan, err := Build([]Profile{{ID: "data", Name: "Data", APN: "internet.example", IPType: IPv4v6, Auth: AuthNone, Enabled: true}}, "data", time.Unix(100, 0))
	if err != nil {
		t.Fatal(err)
	}
	if err := SavePlan(dir, plan); err != nil {
		t.Fatal(err)
	}
	restored, err := LoadPlan(dir)
	if err != nil || restored.ActiveProfile != "data" || len(restored.Profiles) != 1 || restored.Profiles[0].IPType != IPv4v6 {
		t.Fatalf("reopen: %+v %v", restored, err)
	}
	info, err := os.Stat(filepath.Join(dir, ProfilesFileName))
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("private storage: %v %v", info, err)
	}
}
func TestInvalidCellularDocumentsCannotBecomeAPlan(t *testing.T) {
	for _, raw := range []string{`{"schemaVersion":"1","profiles":[]} {}`, `{"schemaVersion":"1","profiles":[],"unknown":true}`, `{"schemaVersion":"9","profiles":[]}`, `{"schemaVersion":"1","profiles":[],"activeProfile":"missing"}`} {
		if _, err := Parse([]byte(raw)); err == nil {
			t.Fatal("invalid or trailing cellular document accepted")
		}
	}
	dir := cellularPrivateDir(t)
	bad := []byte("{incomplete")
	if err := os.WriteFile(filepath.Join(dir, ProfilesFileName), bad, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadPlan(dir); !errors.Is(err, ErrPlanCorrupt) {
		t.Fatalf("corruption was hidden: %v", err)
	}
	if err := SavePlan(dir, Plan{SchemaVersion: SchemaVersion}); err == nil {
		t.Fatal("corrupt evidence overwritten")
	}
	raw, _ := os.ReadFile(filepath.Join(dir, ProfilesFileName))
	if string(raw) != string(bad) {
		t.Fatal("corrupt file changed")
	}
}
func TestCellularPlanReaderRejectsExternalSymlink(t *testing.T) {
	dir := cellularPrivateDir(t)
	external := filepath.Join(cellularPrivateDir(t), "foreign.json")
	if err := os.WriteFile(external, []byte(`{"schemaVersion":"1","profiles":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(external, filepath.Join(dir, ProfilesFileName)); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadPlan(dir); err == nil {
		t.Fatal("external plan symlink followed")
	}
	if err := SavePlan(dir, Plan{SchemaVersion: SchemaVersion}); err == nil {
		t.Fatal("unsafe existing plan silently replaced")
	}
}
