// intent.go: the durable pending-intent journal for WireGuard
// mutations (F1). Every kernel mutation is staged BEFORE any effect:
// the journal records the operation and the affected before-state, so
// a crash between the kernel effect and the catalog commit leaves an
// explicit recovery witness on disk instead of a silently diverging
// catalog. The journal is a bounded private document; it is cleared
// when the operation reaches its durable end (commit or clean undo).
package wireguard

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/CrazyDuckLab/DuckOS/internal/persist"
	"github.com/CrazyDuckLab/DuckOS/internal/privatefile"
)

// Pending intent operation kinds.
const (
	IntentUpsertServer = "upsert-server"
	IntentRemoveServer = "remove-server"
	IntentUpsertPeer   = "upsert-peer"
	IntentRemovePeer   = "remove-peer"
)

// PendingIntent is the staged durable intent: what was about to change
// and what the affected state looked like before the effect.
type PendingIntent struct {
	Op     string          `json:"op"`
	Before json.RawMessage `json:"before,omitempty"`
	Next   json.RawMessage `json:"next,omitempty"`
}

func pendingPath(dir string) string { return filepath.Join(dir, "pending.json") }

// ErrIntentPending refuses a new staged intent while an earlier one is
// unresolved: overwriting pending.json would destroy the first
// operation's recovery evidence (audit: TestAuditWGSecondIntentPreservesFirst).
var ErrIntentPending = errors.New("wireguard intent: an earlier intent is still pending; complete or recover it first")

// StageIntent durably records the intent before any kernel effect. A
// staging failure refuses the mutation (fail-closed): without the
// journal an interrupted apply would be unrecoverable by design. An
// already-pending intent is preserved and the new stage is refused.
func (c *FileCatalog) StageIntent(op string, before, next any) error {
	if _, pending, err := c.LoadIntent(); err != nil {
		return err // corrupt journal fails closed
	} else if pending {
		return ErrIntentPending
	}
	raw, err := json.Marshal(PendingIntent{Op: op, Before: mustJSON(before), Next: mustJSON(next)})
	if err != nil {
		return fmt.Errorf("wireguard intent: encode: %w", err)
	}
	if err := privatefile.Write(pendingPath(c.dir), raw, 64<<10); err != nil {
		return err
	}
	// Make the intent removal itself durable: sync the parent directory
	// so a power failure cannot resurrect a cleared journal and replay
	// an already-completed operation.
	if dir, err := os.Open(c.dir); err == nil {
		dirSyncErr := dir.Sync()
		closeErr := dir.Close()
		if dirSyncErr != nil {
			return fmt.Errorf("wireguard intent: directory sync after write: %w", dirSyncErr)
		}
		if closeErr != nil {
			return fmt.Errorf("wireguard intent: directory close: %w", closeErr)
		}
	}
	return nil
}

// ClearIntent removes the journal after the operation reached its
// durable end and syncs the parent directory so a power failure cannot
// resurrect the cleared intent and replay a finished operation. A
// failed clear is surfaced: a stale intent triggers the recovery path
// on the next start, which is honest — not a fake clean.
func (c *FileCatalog) ClearIntent() error {
	if err := os.Remove(pendingPath(c.dir)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("wireguard intent: clear: %w", err)
	}
	// The clear itself must be durable: an unconfirmed parent-directory
	// sync is an UNCERTAIN outcome — the intent may reappear after a
	// power failure and replay a finished operation. Callers surface it
	// instead of reporting a fake clean (seam-injectable for tests).
	if err := clearDirSync(c.dir); err != nil {
		return fmt.Errorf("%w: wireguard intent clear directory", persist.ErrUncertain)
	}
	return nil
}

// clearDirSync is the injectable seam for the parent-directory sync
// after a journal clear.
var clearDirSync = privatefile.SyncDirectory

// LoadIntent returns the staged intent. ok=false means no intent is
// pending; a corrupt journal surfaces as an error so the caller fails
// closed instead of silently ignoring a recovery witness.
func (c *FileCatalog) LoadIntent() (PendingIntent, bool, error) {
	raw, err := privatefile.Read(pendingPath(c.dir), 64<<10)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return PendingIntent{}, false, nil
		}
		return PendingIntent{}, false, fmt.Errorf("wireguard intent: read failed: %w", err)
	}
	var p PendingIntent
	if json.Unmarshal(raw, &p) != nil || p.Op == "" {
		return PendingIntent{}, false, errors.New("wireguard intent: journal is corrupt")
	}
	return p, true, nil
}

// IntentJournal is the durable staging capability the mutation
// orchestrator requires (implemented by FileCatalog; tests use an
// in-memory fake with fault seams).
type IntentJournal interface {
	StageIntent(op string, before, next any) error
	ClearIntent() error
	LoadIntent() (PendingIntent, bool, error)
}

func mustJSON(v any) json.RawMessage {
	if v == nil {
		return nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	return raw
}

// fakeIntentJournal is the in-memory test seam with fault injection.
type fakeIntentJournal struct {
	staged     *PendingIntent
	stageErr   error
	clearErr   error
	corrupt    bool
	stageCalls int
}

func newFakeIntents() *fakeIntentJournal { return &fakeIntentJournal{} }

func (f *fakeIntentJournal) StageIntent(op string, before, next any) error {
	f.stageCalls++
	if f.stageErr != nil {
		return f.stageErr
	}
	f.staged = &PendingIntent{Op: op, Before: mustJSON(before), Next: mustJSON(next)}
	return nil
}
func (f *fakeIntentJournal) ClearIntent() error {
	if f.clearErr != nil {
		return f.clearErr
	}
	f.staged = nil
	return nil
}
func (f *fakeIntentJournal) LoadIntent() (PendingIntent, bool, error) {
	if f.corrupt {
		return PendingIntent{}, false, errors.New("wireguard intent: journal is corrupt")
	}
	if f.staged == nil {
		return PendingIntent{}, false, nil
	}
	return *f.staged, true, nil
}
