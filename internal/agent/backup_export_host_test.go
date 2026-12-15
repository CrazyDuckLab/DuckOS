// agent/backup_export_host_test.go: the export host contracts —
// signed durable envelopes, honest unavailability without signing
// material, download identity validation and the interrupted-export
// guarantee (no partial envelope is ever committed).
package agent

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CrazyDuckLab/DuckOS/internal/backup"
)

func exportFixture(t *testing.T, withSigner bool) (*BackupExportHost, string) {
	t.Helper()
	dir := t.TempDir()
	// Authoritative state for two domains inside the fixture root:
	// the host walks DefaultInventory paths, so the test rewrites
	// the domain roots through a chroot-like prefix helper.
	root := filepath.Join(dir, "state")
	for _, p := range []string{"/var/lib/duckos/config", "/var/lib/duckos/identity", "/var/lib/duckos-agent/network", "/var/lib/duckos-agent/vault/records"} {
		if err := os.MkdirAll(root+p, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "/var/lib/duckos/config/state.json"), []byte(`{"schemaVersion":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "/var/lib/duckos/identity/records.log"), []byte(`{"op":"enroll"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "/var/lib/duckos-agent/network/state.json"), []byte(`{"version":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "/var/lib/duckos-agent/vault/records/r1.json"), []byte(`{"ciphertext":"x"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var signer BackupSigner
	if withSigner {
		_, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		signer = func(manifestJSON []byte) ([]byte, error) { return ed25519.Sign(priv, manifestJSON), nil }
	}
	host := NewBackupExportHost(signer, "test-version", "host-test")
	host.Dir = filepath.Join(dir, "backups")
	return host, dir
}

func TestBackupExportProducesSignedDurableEnvelope(t *testing.T) {
	// The inventory roots are redirected to the fixture through the
	// host's Inventory seam; production uses the real filesystem.
	host, dir := exportFixture(t, true)
	fixRoot = filepath.Join(dir, "state")
	host.Inventory = func() []backup.Domain {
		ds := backup.DefaultInventory()
		for i := range ds {
			ds[i].Root = filepath.Join(fixRoot, ds[i].Root)
		}
		return ds
	}

	req := httptest.NewRequest(http.MethodPost, BackupExportPath, strings.NewReader(`{"reason":"rc4-test","operator":"owner"}`))
	rec := httptest.NewRecorder()
	host.ServeBackupExport(rec, req)
	res := rec.Result()
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("export must be created, got %d: %s", res.StatusCode, rec.Body.String())
	}
	var meta struct {
		ID         string             `json:"id"`
		Entries    int                `json:"entries"`
		Exclusions []backup.Exclusion `json:"exclusions"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &meta); err != nil {
		t.Fatalf("meta decode: %v", err)
	}
	if meta.Entries < 3 {
		t.Fatalf("expected at least 3 entries, got %+v", meta)
	}
	envelopePath := filepath.Join(host.Dir, meta.ID+EnvelopeSuffix)
	data, err := os.ReadFile(envelopePath)
	if err != nil {
		t.Fatalf("durable envelope missing: %v", err)
	}
	env, err := backup.LoadEnvelope(bytes.NewReader(data), 0)
	if err != nil {
		t.Fatalf("stored envelope must load: %v", err)
	}
	if _, res2, err := backup.RestoreEnvelope(env, backup.RestoreOptions{DryRun: true}); err != nil || res2.Entries != meta.Entries {
		t.Fatalf("stored envelope must restore: %v", err)
	}
	// No .part file may survive a committed export.
	if leftovers, _ := filepath.Glob(filepath.Join(host.Dir, "*.part")); len(leftovers) != 0 {
		t.Fatalf("interrupted-export artifacts must not survive: %v", leftovers)
	}
	// The exclusions record the secret policy honestly.
	found := false
	for _, e := range meta.Exclusions {
		if strings.Contains(e.Path, "master.key") {
			found = true
		}
	}
	if !found {
		t.Fatalf("master key exclusion must be reported, got %+v", meta.Exclusions)
	}
}

var fixRoot string

func TestBackupExportWithoutSignerRefused(t *testing.T) {
	host, _ := exportFixture(t, false)
	req := httptest.NewRequest(http.MethodPost, BackupExportPath, nil)
	rec := httptest.NewRecorder()
	host.ServeBackupExport(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("unsigned export must be refused with 503, got %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "backup_signer_unavailable") {
		t.Fatalf("typed refusal expected, got %s", rec.Body.String())
	}
}

func TestBackupDownloadValidatesIdentity(t *testing.T) {
	host, _ := exportFixture(t, true)
	// A non-canonical id is refused before any path is built.
	req := httptest.NewRequest(http.MethodGet, BackupExportPath+"?id=../etc/passwd", nil)
	rec := httptest.NewRecorder()
	host.ServeBackupExport(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("path traversal id must be refused, got %d", rec.Code)
	}
	// A canonical but absent id is an honest 404.
	req = httptest.NewRequest(http.MethodGet, BackupExportPath+"?id=20260101T000000Z-deadbeef", nil)
	rec = httptest.NewRecorder()
	host.ServeBackupExport(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("absent envelope must be 404, got %d", rec.Code)
	}
}
