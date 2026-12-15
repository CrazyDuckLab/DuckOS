package agent

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/backup"
)

// backupCatalog lists the durable envelopes in the export store and
// projects each manifest into the public BackupSummary. It is the
// production BackupObserver: without it the G17 catalog read answered
// 503 "backup catalog not configured" on every installed host (two-VM
// witness on duck-lab-a / duck-lab-b) even though the export surface
// wrote envelopes into the same directory.
type BackupCatalogObserver struct {
	// Dir is the durable envelope store (the export host writes
	// envelopes here; the catalog lists them).
	Dir string
}

func (c *BackupCatalogObserver) List(_ context.Context) ([]BackupSummary, error) {
	entries, err := os.ReadDir(c.Dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			// An empty store is a valid catalog, not a failure.
			return []BackupSummary{}, nil
		}
		return nil, err
	}
	out := make([]BackupSummary, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), EnvelopeSuffix) {
			continue
		}
		id := strings.TrimSuffix(e.Name(), EnvelopeSuffix)
		sum := BackupSummary{
			BackupID:  id,
			Mode:      "envelope",
			Portable:  true,
			CreatedAt: timeOfDirEntry(e),
			Note:      "on-disk envelope",
		}
		if info, err := e.Info(); err == nil {
			sum.SizeBytes = info.Size()
			sum.CreatedAt = info.ModTime().UTC()
		}
		if env, err := loadEnvelopeFromFile(filepath.Join(c.Dir, e.Name())); err == nil {
			sum.CreatedAt = env.Manifest.CreatedAt
			sum.ComponentCount = len(env.Manifest.Entries)
			sum.Hostname = env.Manifest.HostID
			sum.Note = env.Manifest.Reason
			if info, err := os.Stat(filepath.Join(c.Dir, e.Name())); err == nil {
				sum.SizeBytes = info.Size()
			}
			// Secret policy: the manifest carries no plaintext
			// credentials by construction (secret domains are
			// excluded from the inventory).
			sum.SecretGated = false
		}
		out = append(out, sum)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].BackupID > out[j].BackupID })
	return out, nil
}

func (c *BackupCatalogObserver) Plan(_ context.Context, id string) (RestorePlanSummary, error) {
	// The restore plan surface stays with the dedicated restore host;
	// the catalog projects an honest empty plan for unknown ids.
	return RestorePlanSummary{GeneratedAt: time.Now().UTC(), Safe: false,
		Conflicts: []string{"restore planning is handled by the dedicated restore surface"}}, nil
}

func loadEnvelopeFromFile(path string) (*backup.Envelope, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return backup.LoadEnvelope(f, 64<<20)
}

func timeOfDirEntry(e os.DirEntry) time.Time {
	if info, err := e.Info(); err == nil {
		return info.ModTime().UTC()
	}
	return time.Now().UTC()
}
