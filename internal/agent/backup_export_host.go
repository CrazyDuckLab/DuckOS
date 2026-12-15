// agent/backup_export_host.go: the production backup export host.
//
//	POST /agent/v1/backup/export — collect the authoritative state
//	domains, build a signed envelope and store it durably.
//	GET  /agent/v1/backup/export?id=… — return the envelope bytes
//	(the engine proxy streams them to the operator).
//	GET  /agent/v1/backup/export — list the stored envelopes.
//
// The signer is injected by the composition root: backups are signed
// with the same Ed25519 upgrade signing material the OTA path uses,
// so an envelope verified by the installer is verified here too. A
// host without signing material reports honestly unavailable and
// never produces an unsigned envelope.
package agent

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/backup"
)

// BackupExportPath is the IPC route prefix.
const BackupExportPath = "/agent/v1/backup/export"

// BackupExportMaxBytes caps the export request body.
const BackupExportMaxBytes = 16 * 1024

// BackupDir is the durable envelope store.
const BackupDir = "/var/lib/duckos/backups"

// EnvelopeSuffix marks an on-disk backup envelope.
const EnvelopeSuffix = ".duckbk"

// BackupSigner signs the canonical manifest bytes; it is the
// builder's Signer contract re-exported at the agent boundary.
type BackupSigner = backup.Signer

// backupExportMeta is the operator-visible envelope descriptor.
type backupExportMeta struct {
	ID            string             `json:"id"`
	CreatedAt     int64              `json:"createdAt"`
	DuckOSVersion string             `json:"duckosVersion"`
	HostID        string             `json:"hostId,omitempty"`
	Reason        string             `json:"reason,omitempty"`
	Operator      string             `json:"operator,omitempty"`
	Entries       int                `json:"entries"`
	TotalBytes    int64              `json:"totalBytes"`
	Exclusions    []backup.Exclusion `json:"exclusions"`
	Domains       []string           `json:"domains"`
	// RestorePlan lists the domains restore can bring back; the
	// secret-material policy is part of the metadata so the UI
	// never implies a backup carries plaintext credentials.
	SecretPolicy string `json:"secretPolicy"`
}

// BackupExportHost owns the durable envelope store.
type BackupExportHost struct {
	// Dir overrides the envelope store (tests). Empty resolves to
	// BackupDir.
	Dir string
	// Signer signs manifests. Nil means the host cannot produce a
	// signed envelope and every export reports honestly unavailable.
	Signer BackupSigner
	// Version is the running DuckOS version stamped into manifests.
	Version string
	// HostID identifies this installation.
	HostID string
	// Inventory overrides the domain inventory (tests). The
	// composition root never sets it: production always walks
	// DefaultInventory.
	Inventory func() []backup.Domain
}

// NewBackupExportHost wires the production host.
func NewBackupExportHost(signer BackupSigner, version, hostID string) *BackupExportHost {
	return &BackupExportHost{Signer: signer, Version: version, HostID: hostID}
}

func (h *BackupExportHost) dir() string {
	if h.Dir != "" {
		return h.Dir
	}
	return BackupDir
}

var backupIDPattern = regexp.MustCompile(`^[0-9]{8}T[0-9]{6}Z-[0-9a-f]{8}$`)

// ServeBackupExport dispatches the export surface.
func (h *BackupExportHost) ServeBackupExport(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	switch r.Method {
	case http.MethodPost:
		h.handleExport(w, r)
	case http.MethodGet:
		if r.URL.RawQuery == "" {
			h.handleList(w, r)
			return
		}
		h.handleDownload(w, r)
	default:
		w.Header().Set("Allow", "GET, POST")
		problem(w, 405, "method_not_allowed")
	}
}

func (h *BackupExportHost) handleExport(w http.ResponseWriter, r *http.Request) {
	if r.ContentLength > BackupExportMaxBytes {
		problem(w, 413, "payload_too_large")
		return
	}
	defer r.Body.Close()
	var body struct {
		Reason   string `json:"reason"`
		Operator string `json:"operator"`
	}
	if r.ContentLength != 0 {
		raw, err := io.ReadAll(io.LimitReader(r.Body, BackupExportMaxBytes+1))
		if err != nil || len(raw) > BackupExportMaxBytes {
			problem(w, 400, "invalid_request")
			return
		}
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&body); err != nil {
			problem(w, 400, "invalid_request")
			return
		}
	}
	if h.Signer == nil {
		writeBackupJSON(w, http.StatusServiceUnavailable, map[string]any{
			"error": map[string]string{"code": "backup_signer_unavailable", "message": "no signing material is configured; unsigned backups are refused"},
		})
		return
	}
	if len(body.Reason) > 256 || (body.Operator != "" && len(body.Operator) > 64) {
		problem(w, 400, "invalid_request")
		return
	}

	inventory := h.Inventory
	if inventory == nil {
		inventory = backup.DefaultInventory
	}
	res, err := backup.CollectInventory(inventory(), backup.InventoryOptions{})
	if err != nil {
		writeBackupJSON(w, http.StatusServiceUnavailable, map[string]any{
			"error": map[string]string{"code": "backup_inventory_failed", "message": bounded(err.Error())},
		})
		return
	}
	// The secret-material policy is part of every export report:
	// the operator sees exactly which state a backup does not carry
	// regardless of what exists on this host.
	res.Exclusions = append(res.Exclusions, backup.SecretExclusions()...)
	if len(res.Entries) == 0 {
		writeBackupJSON(w, http.StatusConflict, map[string]any{
			"error": map[string]string{"code": "backup_empty_state", "message": "no authoritative state exists on this host"},
		})
		return
	}
	now := time.Now().UTC()
	m, err := backup.Build(res.Entries, h.HostID, h.Version, body.Reason, body.Operator, now)
	if err != nil {
		writeBackupJSON(w, http.StatusConflict, map[string]any{
			"error": map[string]string{"code": "backup_manifest_invalid", "message": bounded(err.Error())},
		})
		return
	}
	if err := os.MkdirAll(h.dir(), 0o700); err != nil {
		writeBackupJSON(w, http.StatusServiceUnavailable, map[string]any{
			"error": map[string]string{"code": "backup_store_unavailable", "message": bounded(err.Error())},
		})
		return
	}
	id := now.Format("20060102T150405Z") + "-" + backupShortHash(m.Entries)
	target := filepath.Join(h.dir(), id+EnvelopeSuffix)
	if _, err := os.Stat(target); err == nil {
		writeBackupJSON(w, http.StatusConflict, map[string]any{
			"error": map[string]string{"code": "backup_id_conflict", "message": "an envelope with this identity already exists"},
		})
		return
	}
	tmp := target + ".part"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		writeBackupJSON(w, http.StatusServiceUnavailable, map[string]any{
			"error": map[string]string{"code": "backup_store_unavailable", "message": bounded(err.Error())},
		})
		return
	}
	if err := backup.BuildEnvelope(m, backup.Signer(h.Signer), res.Sources, f); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		writeBackupJSON(w, http.StatusConflict, map[string]any{
			"error": map[string]string{"code": "backup_build_failed", "message": bounded(err.Error())},
		})
		return
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		writeBackupJSON(w, http.StatusServiceUnavailable, map[string]any{
			"error": map[string]string{"code": "backup_store_unavailable", "message": bounded(err.Error())},
		})
		return
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		writeBackupJSON(w, http.StatusServiceUnavailable, map[string]any{
			"error": map[string]string{"code": "backup_store_unavailable", "message": bounded(err.Error())},
		})
		return
	}
	// The rename is the commit boundary: an interrupted export
	// leaves only the .part file, never a half envelope.
	if err := os.Rename(tmp, target); err != nil {
		_ = os.Remove(tmp)
		writeBackupJSON(w, http.StatusServiceUnavailable, map[string]any{
			"error": map[string]string{"code": "backup_store_unavailable", "message": bounded(err.Error())},
		})
		return
	}
	writeBackupJSON(w, http.StatusCreated, backupExportMeta{
		ID: id, CreatedAt: now.Unix(), DuckOSVersion: h.Version, HostID: h.HostID,
		Reason: body.Reason, Operator: body.Operator,
		Entries: len(res.Entries), Exclusions: res.Exclusions, Domains: res.Domains,
		SecretPolicy: "ciphertext vault records are exported; master key and rendered plaintext are excluded and re-materialised at apply time",
	})
}

func (h *BackupExportHost) handleList(w http.ResponseWriter, _ *http.Request) {
	entries, err := os.ReadDir(h.dir())
	if err != nil && !os.IsNotExist(err) {
		writeBackupJSON(w, http.StatusServiceUnavailable, map[string]any{
			"error": map[string]string{"code": "backup_store_unavailable", "message": bounded(err.Error())},
		})
		return
	}
	out := []backupExportMeta{}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), EnvelopeSuffix) {
			continue
		}
		id := strings.TrimSuffix(e.Name(), EnvelopeSuffix)
		meta := backupExportMeta{ID: id, SecretPolicy: "ciphertext vault records only; see the export report for exclusions"}
		if st, err := e.Info(); err == nil {
			meta.CreatedAt = st.ModTime().Unix()
			meta.TotalBytes = st.Size()
		}
		out = append(out, meta)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID > out[j].ID })
	writeBackupJSON(w, http.StatusOK, map[string]any{"backups": out})
}

func (h *BackupExportHost) handleDownload(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	if !backupIDPattern.MatchString(id) {
		writeBackupJSON(w, http.StatusBadRequest, map[string]any{
			"error": map[string]string{"code": "invalid_request", "message": "id must match the canonical envelope identity"},
		})
		return
	}
	target := filepath.Join(h.dir(), id+EnvelopeSuffix)
	data, err := os.ReadFile(target)
	if err != nil {
		if os.IsNotExist(err) {
			writeBackupJSON(w, http.StatusNotFound, map[string]any{
				"error": map[string]string{"code": "backup_not_found", "message": "no envelope with this identity"},
			})
			return
		}
		writeBackupJSON(w, http.StatusServiceUnavailable, map[string]any{
			"error": map[string]string{"code": "backup_store_unavailable", "message": bounded(err.Error())},
		})
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("X-Backup-Id", id)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func backupShortHash(entries []backup.Entry) string {
	sum := 0
	for _, e := range entries {
		for i := 0; i < len(e.Path); i++ {
			sum = sum*131 + int(e.Path[i])
		}
		sum += int(e.Size)
	}
	return fmt.Sprintf("%08x", uint32(sum))
}

func writeBackupJSON(w http.ResponseWriter, status int, body any) {
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func bounded(s string) string {
	if len(s) > 240 {
		return s[:240]
	}
	return s
}
