package agent

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/backup"
)

func TestBackupCatalogListsEnvelopes(t *testing.T) {
	dir := t.TempDir()
	// An absent store is an honest empty catalog.
	c := &BackupCatalogObserver{Dir: filepath.Join(dir, "missing")}
	got, err := c.List(context.Background())
	if err != nil {
		t.Fatalf("absent store: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("absent store must list zero, got %d", len(got))
	}
	// A non-envelope file is skipped.
	c = &BackupCatalogObserver{Dir: dir}
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err = c.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("non-envelope files must be skipped, got %d", len(got))
	}
	// A real envelope is projected into the summary (built through the
	// production builder so the catalog exercises the real format).
	now := time.Unix(1762500000, 0).UTC()
	data := []byte("nameserver 9.9.9.9\n")
	sum := sha256.Sum256(data)
	entry := backup.Entry{
		Path: "config/resolv.conf", Kind: backup.KindConfig, Size: int64(len(data)),
		Mode: 0o600, MTime: now.Unix(), Owner: "duckos-agent",
		Digest: hex.EncodeToString(sum[:]),
	}
	m, err := backup.Build([]backup.Entry{entry}, "host-1", "test", "regression", "owner", now)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, "20260101T000000Z-abcdef01"+EnvelopeSuffix))
	if err != nil {
		t.Fatal(err)
	}
	signer := backup.Signer(func(manifestJSON []byte) ([]byte, error) {
		return []byte("stub-signature"), nil
	})
	if err := backup.BuildEnvelope(m, signer, map[string]backup.Source{
		"config/resolv.conf": {Entry: entry, Data: func() (io.Reader, error) { return bytes.NewReader(data), nil }},
	}, f); err != nil {
		f.Close()
		t.Fatalf("build envelope: %v", err)
	}
	f.Close()
	c = &BackupCatalogObserver{Dir: dir}
	got, err = c.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("envelope must be listed, got %d", len(got))
	}
	if got[0].BackupID != "20260101T000000Z-abcdef01" {
		t.Fatalf("backupId mismatch: %q", got[0].BackupID)
	}
	if got[0].Mode != "envelope" || !got[0].Portable {
		t.Fatalf("summary projection mismatch: %+v", got[0])
	}
}
