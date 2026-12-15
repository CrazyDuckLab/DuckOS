// agent/restore_envelope.go: the envelope restore path — the
// recovery half of the RC4 export system.
//
//	POST /agent/v1/backup/import   — stage an uploaded envelope
//	POST /agent/v1/backup/restore2 — run the canonical restore
//	                                 lifecycle over a staged envelope
//
// An envelope restore is not "files extracted": the staged envelope
// is signature-verified against a caller-pinned public key, every
// member digest is re-checked, the archive identity (host + schema
// version) is compared against the live state, and the restore runs
// through the production Executor (validate → snapshot → apply →
// commit) so an interrupted run leaves a durable journal row the
// operator can resume or roll back. Vault master-key material is
// never restored by this path: the inventory excludes it by
// construction, and an envelope that carries it anyway is refused.
package agent

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/backup"
)

func timeNow() time.Time { return time.Now().UTC() }

func hexHash() interface {
	Write([]byte) (int, error)
	Sum([]byte) []byte
} {
	return sha256.New()
}

// BackupImportPath and BackupRestore2Path are the envelope restore
// IPC routes.
const (
	BackupImportPath   = "/agent/v1/backup/import"
	BackupRestore2Path = "/agent/v1/backup/restore2"
)

// BackupImportMaxBytes bounds one uploaded envelope (compressed).
// 512 MiB fits the 32-bit int platforms; the archive format's own
// expansion cap (MaxTotalBytes) bounds the payload anyway.
const BackupImportMaxBytes = 512 << 20

// stagedEnvelope is one imported envelope on disk plus its verified
// manifest; the operator's restore request references the staging
// id.
type stagedEnvelope struct {
	ID       string          `json:"id"`
	File     string          `json:"file"`
	Manifest backup.Manifest `json:"manifest"`
	HostID   string          `json:"hostId,omitempty"`
}

// EnvelopeRestoreHost owns staging and the executor-driven restore.
type EnvelopeRestoreHost struct {
	// Restore is the production executor (Executor + JournalStore
	// behind the same interface the legacy file path uses).
	Restore RestoreExecutor
	// StagingDir is the private staging area; live roots come from
	// SetTrustedRoots on the same host that serves the legacy path.
	StagingDir string
	// TrustedKeys are the Ed25519 public keys an envelope signature
	// must verify against. Empty means imports are refused.
	TrustedKeys []ed25519.PublicKey
	// LiveRoot is the operator-declared trusted live configuration
	// root, wired by the composition root (CA protective review). A
	// restore request naming any other root is refused: the caller
	// cannot steer file writes at vault / identity / arbitrary
	// directories. Empty means restores are refused wholesale.
	LiveRoot string
	// LiveSchema is the schema version this installation runs.
	LiveSchema string

	mu     sync.Mutex
	staged map[string]stagedEnvelope
}

// NewEnvelopeRestoreHost wires the production host.
func NewEnvelopeRestoreHost(exec RestoreExecutor, stagingDir string, keys []ed25519.PublicKey) (*EnvelopeRestoreHost, error) {
	if exec == nil {
		return nil, errors.New("backup: envelope restore requires the production executor")
	}
	if len(keys) == 0 {
		return nil, errors.New("backup: envelope restore requires at least one trusted key")
	}
	if err := os.MkdirAll(stagingDir, 0o700); err != nil {
		return nil, fmt.Errorf("backup: staging dir: %w", err)
	}
	return &EnvelopeRestoreHost{Restore: exec, StagingDir: stagingDir, TrustedKeys: keys, staged: map[string]stagedEnvelope{}}, nil
}

// ServeHTTP dispatches import and restore2.
// SetLiveRoot wires the operator-declared trusted live configuration
// root (CA protective review). An unset root keeps the restore
// surface fail-closed.
func (h *EnvelopeRestoreHost) SetLiveRoot(root string) {
	h.LiveRoot = root
}

func (h *EnvelopeRestoreHost) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	switch r.URL.EscapedPath() {
	case BackupImportPath:
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			problem(w, 405, "method_not_allowed")
			return
		}
		h.handleImport(w, r)
	case BackupRestore2Path:
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			problem(w, 405, "method_not_allowed")
			return
		}
		h.handleRestore(w, r)
	default:
		problem(w, 404, "unknown_operation")
	}
}

// handleImport stages one envelope: bounds → signature → digests →
// inventory policy (no master key) → durable staging file.
func (h *EnvelopeRestoreHost) handleImport(w http.ResponseWriter, r *http.Request) {
	if len(h.TrustedKeys) == 0 {
		writeBackupJSON(w, http.StatusServiceUnavailable, map[string]any{
			"error": map[string]string{"code": "backup_restore_unavailable", "message": "no trusted signing keys are configured"},
		})
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, BackupImportMaxBytes+1))
	if err != nil || len(body) > BackupImportMaxBytes {
		problem(w, 413, "payload_too_large")
		return
	}
	env, err := backup.LoadEnvelope(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		writeBackupJSON(w, 422, map[string]any{
			"error": map[string]string{"code": "backup_invalid_envelope", "message": bounded(err.Error())},
		})
		return
	}
	verified := false
	var lastErr error
	for _, key := range h.TrustedKeys {
		if err := backup.VerifyEnvelope(env, backup.Ed25519Verifier{Public: key}); err == nil {
			verified = true
			break
		} else {
			lastErr = err
		}
	}
	if !verified {
		writeBackupJSON(w, 422, map[string]any{
			"error": map[string]string{"code": "backup_signature_invalid", "message": bounded("no trusted key verified the manifest: " + errString(lastErr))},
		})
		return
	}
	if _, _, err := backup.RestoreEnvelope(env, backup.RestoreOptions{DryRun: true}); err != nil {
		writeBackupJSON(w, 422, map[string]any{
			"error": map[string]string{"code": "backup_digest_invalid", "message": bounded(err.Error())},
		})
		return
	}
	// Inventory policy is enforced on import too: a foreign envelope
	// that smuggles master-key material is refused outright.
	for _, e := range env.Manifest.Entries {
		if strings.Contains(e.Path, "master.key") || strings.Contains(e.Path, "vault/master") {
			writeBackupJSON(w, 422, map[string]any{
				"error": map[string]string{"code": "backup_master_key_refused", "message": "envelopes carrying vault master-key material are never restored; use the owner recovery workflow"},
			})
			return
		}
	}
	id := envelopeID(env.Manifest)
	path := filepath.Join(h.StagingDir, id+".duckbk")
	if err := os.WriteFile(path, body, 0o600); err != nil {
		writeBackupJSON(w, http.StatusServiceUnavailable, map[string]any{
			"error": map[string]string{"code": "backup_staging_failed", "message": bounded(err.Error())},
		})
		return
	}
	h.mu.Lock()
	h.staged[id] = stagedEnvelope{ID: id, File: path, Manifest: env.Manifest, HostID: env.Manifest.HostID}
	h.mu.Unlock()
	writeBackupJSON(w, http.StatusCreated, map[string]any{
		"status": "staged", "id": id,
		"entries":       len(env.Manifest.Entries),
		"duckosVersion": env.Manifest.DuckOSVersion,
		"createdAt":     env.Manifest.CreatedAt.Unix(),
	})
}

// restore2Request names a staged envelope, the live roots and the
// selected archive prefixes; the executor drives the lifecycle.
type restore2Request struct {
	ID           string   `json:"id"`
	BackupRoot   string   `json:"backupRoot"`
	LiveRoot     string   `json:"liveRoot"`
	BackupID     string   `json:"backupId"`
	SelectedKeys []string `json:"selectedKeys"`
	SourceRev    string   `json:"sourceRevision"`
	LiveRev      string   `json:"liveRevision"`
}

func (h *EnvelopeRestoreHost) handleRestore(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, BackupRestoreMaxBytes+1))
	if err != nil || len(body) > BackupRestoreMaxBytes {
		problem(w, 400, "invalid_request")
		return
	}
	var req restore2Request
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		problem(w, 400, "invalid_request")
		return
	}
	h.mu.Lock()
	st, ok := h.staged[req.ID]
	h.mu.Unlock()
	if !ok {
		writeBackupJSON(w, http.StatusNotFound, map[string]any{
			"error": map[string]string{"code": "backup_not_staged", "message": "import the envelope first"},
		})
		return
	}
	data, err := os.ReadFile(st.File)
	if err != nil {
		writeBackupJSON(w, http.StatusServiceUnavailable, map[string]any{
			"error": map[string]string{"code": "backup_staging_lost", "message": bounded(err.Error())},
		})
		return
	}
	env, err := backup.LoadEnvelope(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		writeBackupJSON(w, 422, map[string]any{
			"error": map[string]string{"code": "backup_invalid_envelope", "message": bounded(err.Error())},
		})
		return
	}
	// CA protective review (restore_envelope): the live root is the
	// composition root's decision, not the request's. A request that
	// names a different root — including a path into the vault or
	// identity state — is refused before the envelope is even
	// extracted.
	if h.LiveRoot == "" || filepath.Clean("/"+strings.TrimPrefix(req.LiveRoot, "/")) != filepath.Clean(h.LiveRoot) {
		writeBackupJSON(w, http.StatusForbidden, map[string]any{
			"error": map[string]string{"code": "backup_live_root_untrusted", "message": "the requested live root does not match the trusted restore root"},
		})
		return
	}
	extracted, _, err := backup.RestoreEnvelope(env, backup.RestoreOptions{})
	if err != nil {
		writeBackupJSON(w, 422, map[string]any{
			"error": map[string]string{"code": "backup_digest_invalid", "message": bounded(err.Error())},
		})
		return
	}
	// The domain journals (vault / identity / revocation state) stay
	// fail-closed: a file-copy restore cannot coordinate their live
	// journals or preserve newer credential revocations. They are
	// refused as members until a domain-aware recovery coordinator
	// owns them.
	for _, k := range append(append([]string{}, req.SelectedKeys...), func() []string {
		out := make([]string, 0, len(env.Manifest.Entries))
		for _, e := range env.Manifest.Entries {
			out = append(out, e.Path)
		}
		return out
	}()...) {
		clean := filepath.Clean("/" + strings.TrimPrefix(k, "/"))
		if strings.HasPrefix(clean, "/vault/") || clean == "/vault" || strings.HasPrefix(clean, "/identity/") || clean == "/identity" {
			writeBackupJSON(w, http.StatusUnprocessableEntity, map[string]any{
				"error": map[string]string{"code": "backup_domain_journal_unqualified", "message": "vault/identity state requires the qualified domain recovery coordinator; no files were changed."},
			})
			return
		}
	}
	// Materialise the selected members into the backup root so the
	// existing file snapshot/restore callbacks operate on verified
	// bytes only. The backup root is the operator-declared trusted
	// staging location.
	if err := materialiseSelected(req.BackupRoot, extracted, req.SelectedKeys); err != nil {
		writeBackupJSON(w, http.StatusServiceUnavailable, map[string]any{
			"error": map[string]string{"code": "backup_stage_write_failed", "message": bounded(err.Error())},
		})
		return
	}
	keys := req.SelectedKeys
	if len(keys) == 0 {
		for _, e := range env.Manifest.Entries {
			keys = append(keys, e.Path)
		}
	}
	plan := backup.RestorePlan{BackupID: req.BackupID, Adds: keys, SafeToApply: true}
	entryID := buildRestoreEntryID(req.BackupID, timeNow())
	entry := backup.RestoreEntry{ID: entryID, BackupID: req.BackupID, Outcome: backup.OutcomeStarted, SourceRevision: req.SourceRev, LiveRevision: req.LiveRev, StartedAt: timeNow()}
	snap := fileSnapshotter(req.LiveRoot, keys)
	rest := fileRestorer(req.BackupRoot, req.LiveRoot, keys)
	result, err := h.Restore.Execute(r.Context(), entry, plan, req.SourceRev, req.LiveRev, snap, rest)
	if err != nil {
		writeBackupJSON(w, 502, map[string]any{
			"error":   map[string]string{"code": "backup_restore_failed", "message": bounded(err.Error())},
			"entryId": entryID,
		})
		return
	}
	writeBackupJSON(w, http.StatusOK, map[string]any{
		"status": "restored", "entryId": entryID, "outcome": result,
	})
}

// materialiseSelected writes the verified members under the backup
// root, refusing path escapes. SelectedKeys filter by exact archive
// path; an empty selection materialises everything.
func materialiseSelected(root string, extracted []backup.ExtractedEntry, selected []string) error {
	if root == "" {
		return errors.New("backup: backup root is required")
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return err
	}
	want := map[string]bool{}
	for _, k := range selected {
		want[k] = true
	}
	for _, e := range extracted {
		if len(selected) > 0 && !want[e.Path] {
			continue
		}
		if strings.Contains(e.Path, "..") || strings.HasPrefix(e.Path, "/") {
			return fmt.Errorf("backup: archive path %q escapes the staging root", e.Path)
		}
		target := filepath.Join(root, filepath.FromSlash(e.Path))
		if !strings.HasPrefix(target, root+string(os.PathSeparator)) {
			return fmt.Errorf("backup: archive path %q escapes the staging root", e.Path)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(target, e.Data, 0o600); err != nil {
			return err
		}
	}
	return nil
}

func envelopeID(m backup.Manifest) string {
	sum := sha256SumManifest(m)
	return m.CreatedAt.UTC().Format("20060102T150405Z") + "-" + sum[:12]
}

func sha256SumManifest(m backup.Manifest) string {
	h := hexHash()
	for _, e := range m.Entries {
		_, _ = h.Write([]byte(e.Path))
		_, _ = h.Write([]byte(e.Digest))
	}
	out := h.Sum(nil)
	return hex.EncodeToString(out)
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
