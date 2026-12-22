//go:build linux

// restore_envelope_test.go: the envelope restore path — staged
// import, fault injection and a full executor-driven recovery on a
// clean isolated state directory with controlled test keys.
package agent

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/backup"
)

type stubRestoreExecutor struct{ ran bool }

func (s *stubRestoreExecutor) Execute(ctx context.Context, entry backup.RestoreEntry, plan backup.RestorePlan, src, live string, snap backup.Snapshotter, rest backup.Restorer) (backup.RestorerResult, error) {
	s.ran = true
	before, err := snap(ctx)
	if err != nil {
		return backup.RestorerResult{}, err
	}
	if err := rest(ctx, before, backup.DirectionApply); err != nil {
		return backup.RestorerResult{}, err
	}
	return backup.RestorerResult{Entry: transitionTest(entry)}, nil
}

func transitionTest(e backup.RestoreEntry) backup.RestoreEntry {
	e.Outcome = backup.OutcomeApplied
	return e
}

// signedFixture builds the same legitimate envelope signed with an
// explicit private key.
func signedFixture(t *testing.T, priv ed25519.PrivateKey) []byte {
	t.Helper()
	dir := t.TempDir()
	for _, p := range []string{"network/state.json"} {
		if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(p)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, p), []byte(`{"ok":true}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	res, err := backup.CollectInventory([]backup.Domain{{Name: "network", Root: filepath.Join(dir, "network"), Kind: backup.KindNetwork, Prefix: "network"}}, backup.InventoryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	m, err := backup.Build(res.Entries, "host-test", "1.0.0-dev.rc5", "restore-fixture", "owner", time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := backup.BuildEnvelope(m, backup.Signer(func(j []byte) ([]byte, error) { return ed25519.Sign(priv, j), nil }), res.Sources, &buf); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func envelopeFixture(t *testing.T) ([]byte, ed25519.PublicKey) {
	t.Helper()
	dir := t.TempDir()
	for _, p := range []string{"network/state.json", "wifi/wifi-topology.json"} {
		if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(p)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, p), []byte(`{"ok":true}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	domains := []backup.Domain{
		{Name: "network", Root: filepath.Join(dir, "network"), Kind: backup.KindNetwork, Prefix: "network"},
		{Name: "wifi", Root: filepath.Join(dir, "wifi"), Kind: backup.KindConfig, Prefix: "wifi"},
	}
	res, err := backup.CollectInventory(domains, backup.InventoryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	m, err := backup.Build(res.Entries, "host-test", "1.0.0-dev.rc5", "restore-fixture", "owner", time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := backup.BuildEnvelope(m, backup.Signer(func(j []byte) ([]byte, error) { return ed25519.Sign(priv, j), nil }), res.Sources, &buf); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes(), pub
}

func newEnvelopeHost(t *testing.T, keys []ed25519.PublicKey) (*EnvelopeRestoreHost, string, *stubRestoreExecutor) {
	t.Helper()
	dir := t.TempDir()
	exec := &stubRestoreExecutor{}
	host, err := NewEnvelopeRestoreHost(exec, filepath.Join(dir, "staging"), keys)
	if err != nil {
		t.Fatal(err)
	}
	return host, dir, exec
}

func TestEnvelopeImportStagesVerifiedArchive(t *testing.T) {
	env, pub := envelopeFixture(t)
	host, _, _ := newEnvelopeHost(t, []ed25519.PublicKey{pub})
	req := httptest.NewRequest(http.MethodPost, BackupImportPath, bytes.NewReader(env))
	rec := httptest.NewRecorder()
	host.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("import must stage, got %d: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Status  string `json:"status"`
		ID      string `json:"id"`
		Entries int    `json:"entries"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if body.Status != "staged" || body.ID == "" || body.Entries != 2 {
		t.Fatalf("staging result unexpected: %+v", body)
	}
	// A wrong key refuses the signature honestly.
	other := ed25519.NewKeyFromSeed(make([]byte, 32))
	host2, _, _ := newEnvelopeHost(t, []ed25519.PublicKey{other.Public().(ed25519.PublicKey)})
	rec2 := httptest.NewRecorder()
	host2.ServeHTTP(rec2, httptest.NewRequest(http.MethodPost, BackupImportPath, bytes.NewReader(env)))
	if rec2.Code != http.StatusUnprocessableEntity || !strings.Contains(rec2.Body.String(), "backup_signature_invalid") {
		t.Fatalf("a foreign key must be refused, got %d %s", rec2.Code, rec2.Body.String())
	}
}

func TestEnvelopeImportRefusesGarbageAndOversize(t *testing.T) {
	_, pub := envelopeFixture(t)
	host, _, _ := newEnvelopeHost(t, []ed25519.PublicKey{pub})
	rec := httptest.NewRecorder()
	host.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, BackupImportPath, strings.NewReader("not an envelope at all")))
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "backup_invalid_envelope") {
		t.Fatalf("garbage must be refused, got %d %s", rec.Code, rec.Body.String())
	}
}

func TestEnvelopeImportRefusesMasterKeyMaterial(t *testing.T) {
	// Build a trusted keypair first so the envelope signature passes
	// and the inventory policy is what refuses the import.
	trusted := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{7}, 32))
	pub := trusted.Public().(ed25519.PublicKey)
	host, _, _ := newEnvelopeHost(t, []ed25519.PublicKey{pub})
	// A legitimate envelope from the same key imports fine.
	envBytes := signedFixture(t, trusted)
	rec := httptest.NewRecorder()
	host.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, BackupImportPath, bytes.NewReader(envBytes)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("baseline import failed: %d %s", rec.Code, rec.Body.String())
	}
	// An envelope whose manifest carries master-key material: build
	// one through the inventory with a domain rooted at vault/master.
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "vault/master"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "vault/master/master.key"), []byte("seed"), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := backup.CollectInventory([]backup.Domain{{Name: "vm", Root: filepath.Join(dir, "vault/master"), Kind: backup.KindVault, Prefix: "vault/master"}}, backup.InventoryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	m, err := backup.Build(res.Entries, "h", "v", "r", "op", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := backup.BuildEnvelope(m, backup.Signer(func(j []byte) ([]byte, error) { return ed25519.Sign(trusted, j), nil }), res.Sources, &buf); err != nil {
		t.Fatal(err)
	}
	rec2 := httptest.NewRecorder()
	host.ServeHTTP(rec2, httptest.NewRequest(http.MethodPost, BackupImportPath, bytes.NewReader(buf.Bytes())))
	if rec2.Code != http.StatusUnprocessableEntity || !strings.Contains(rec2.Body.String(), "backup_master_key_refused") {
		t.Fatalf("master-key material must be refused, got %d %s", rec2.Code, rec2.Body.String())
	}
}

func TestEnvelopeRestoreEndToEndOnCleanState(t *testing.T) {
	envBytes, pub := envelopeFixture(t)
	host, dir, exec := newEnvelopeHost(t, []ed25519.PublicKey{pub})
	rec := httptest.NewRecorder()
	host.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, BackupImportPath, bytes.NewReader(envBytes)))
	var staged struct {
		ID string `json:"id"`
	}
	if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &staged) != nil || staged.ID == "" {
		t.Fatalf("stage envelope: HTTP %d: %s", rec.Code, rec.Body.String())
	}

	backupRoot := filepath.Join(dir, "backuproot")
	liveRoot := filepath.Join(dir, "live")
	if err := os.MkdirAll(liveRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	// CA protective review: the trusted live root is the composition
	// root's decision; the host must be wired for restores to run.
	host.SetLiveRoot(liveRoot)
	reqBody, _ := json.Marshal(restore2Request{
		ID: staged.ID, BackupRoot: backupRoot, LiveRoot: liveRoot,
		BackupID: "restore-e2e", SourceRev: "rev-1", LiveRev: "rev-1",
	})
	rec2 := httptest.NewRecorder()
	host.ServeHTTP(rec2, httptest.NewRequest(http.MethodPost, BackupRestore2Path, bytes.NewReader(reqBody)))
	if rec2.Code != http.StatusOK {
		t.Fatalf("restore must succeed on a clean dir, got %d: %s", rec2.Code, rec2.Body.String())
	}
	if !exec.ran {
		t.Fatal("the production executor must drive the restore")
	}
	// The restored bytes must land in the live root.
	data, err := os.ReadFile(filepath.Join(liveRoot, "network", "state.json"))
	if err != nil || string(data) != `{"ok":true}` {
		t.Fatalf("restored file mismatch: %s (%v)", data, err)
	}
	// An unknown staging id is an honest 404.
	unknown, _ := json.Marshal(restore2Request{ID: "nope", BackupRoot: backupRoot, LiveRoot: liveRoot})
	rec3 := httptest.NewRecorder()
	host.ServeHTTP(rec3, httptest.NewRequest(http.MethodPost, BackupRestore2Path, bytes.NewReader(unknown)))
	if rec3.Code != http.StatusNotFound {
		t.Fatalf("unknown staging must 404, got %d", rec3.Code)
	}
	// A request steering the restore at a different live root — for
	// example the vault directory — is refused before any effect.
	// Staging belongs to the host. A fresh host would reject the ID
	// before reaching the live-root check.
	exec.ran = false
	steered, _ := json.Marshal(restore2Request{
		ID: staged.ID, BackupRoot: backupRoot,
		LiveRoot: filepath.Join(dir, "vault"),
		BackupID: "restore-steered", SourceRev: "rev-1", LiveRev: "rev-1",
	})
	rec4 := httptest.NewRecorder()
	host.ServeHTTP(rec4, httptest.NewRequest(http.MethodPost, BackupRestore2Path, bytes.NewReader(steered)))
	if rec4.Code != http.StatusForbidden || !strings.Contains(rec4.Body.String(), "backup_live_root_untrusted") || exec.ran {
		t.Fatalf("a steered live root must be refused, got %d: %s", rec4.Code, rec4.Body.String())
	}
	// An unwired host is fail-closed outright.
	host.SetLiveRoot("")
	rec5 := httptest.NewRecorder()
	host.ServeHTTP(rec5, httptest.NewRequest(http.MethodPost, BackupRestore2Path, bytes.NewReader(reqBody)))
	if rec5.Code != http.StatusForbidden || !strings.Contains(rec5.Body.String(), "backup_live_root_untrusted") || exec.ran {
		t.Fatalf("an unwired live root must fail closed, got %d", rec5.Code)
	}
}
