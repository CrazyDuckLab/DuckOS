// watchdog/store.go: durable state for the Safe Mode latch and the
// restart budgets.
//
// The watchdog's security decisions must survive Agent crashes and
// host reboots: a Safe Mode latch that disappears because a process
// restarted is a recovery bypass, and a restart budget that resets on
// reboot turns a crashing service into an infinite loop. The state is
// one small JSON file written atomically (temporary file in the same
// directory, fsync, rename, directory fsync) with 0600.
//
// A corrupt file is never silently reset: the loader returns
// ErrStateCorrupt and the constructor latches Safe Mode — failing
// closed instead of starting permissive.
package watchdog

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/CrazyDuckLab/DuckOS/internal/privatefile"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// StateFileName is the persisted state file inside the Agent state
// directory.
const StateFileName = "watchdog-state.json"

// MaxStateFileBytes bounds the persisted file. Budgets are pruned to
// the policy window before every save, so a healthy state file stays
// tiny; the cap catches runaway corruption instead of masking it.
const MaxStateFileBytes = 256 << 10

// ErrStateCorrupt marks a present-but-invalid state file. The caller
// must refuse to adopt permissive defaults.
var ErrStateCorrupt = errors.New("watchdog: durable state is corrupt")

// BudgetState is one target's restart history as unix-seconds.
type BudgetState struct {
	Restarts []int64 `json:"restarts"`
}

// DurableState is the on-disk model.
type DurableState struct {
	SchemaVersion  string                 `json:"schemaVersion"`
	SafeMode       bool                   `json:"safeMode"`
	SafeModeSince  int64                  `json:"safeModeSince,omitempty"`
	SafeModeReason string                 `json:"safeModeReason,omitempty"`
	Budgets        map[string]BudgetState `json:"budgets"`
	SavedAt        int64                  `json:"savedAt"`
}

const durableSchemaVersion = "1"

// StatePath returns the persisted state file path.
func StatePath(dir string) string { return filepath.Join(dir, StateFileName) }

// SaveState atomically persists the state. Budgets outside the policy
// window are pruned first so the file tracks the live decision set.
func SaveState(dir string, st DurableState, window time.Duration, now time.Time) error {
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0022 != 0 {
		return fmt.Errorf("watchdog: state directory is unavailable or unsafe")
	}
	if st.SchemaVersion == "" {
		st.SchemaVersion = durableSchemaVersion
	}
	cutoff := now.Add(-window).Unix()
	for name, b := range st.Budgets {
		kept := b.Restarts[:0]
		for _, at := range b.Restarts {
			if at > cutoff {
				kept = append(kept, at)
			}
		}
		if len(kept) == 0 {
			delete(st.Budgets, name)
			continue
		}
		b.Restarts = kept
		st.Budgets[name] = b
	}
	st.SavedAt = now.Unix()
	data, err := json.Marshal(st)
	if err != nil {
		return err
	}
	if len(data) > MaxStateFileBytes {
		return errors.New("watchdog: state exceeds bound")
	}
	return atomicWriteFile(StatePath(dir), data)
}

// LoadState reads the persisted state. A missing file returns a fresh
// state and os.ErrNotExist so callers can distinguish "never latched"
// from "unreadable". A present-but-invalid file returns
// ErrStateCorrupt wrapped with the reason.
func LoadState(dir string) (DurableState, error) {
	raw, err := privatefile.Read(StatePath(dir), MaxStateFileBytes)
	if err != nil {
		return DurableState{}, err
	}
	if len(raw) > MaxStateFileBytes {
		return DurableState{}, fmt.Errorf("%w: file exceeds %d bytes", ErrStateCorrupt, MaxStateFileBytes)
	}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	var st DurableState
	if err := dec.Decode(&st); err != nil {
		return DurableState{}, fmt.Errorf("%w: %v", ErrStateCorrupt, err)
	}
	if dec.Decode(new(any)) != io.EOF {
		return DurableState{}, fmt.Errorf("%w: trailing data", ErrStateCorrupt)
	}
	if len(st.Budgets) > 64 {
		return DurableState{}, fmt.Errorf("%w: too many budgets", ErrStateCorrupt)
	}
	for name, b := range st.Budgets {
		if name == "" || len(name) > 128 || len(b.Restarts) > 4096 {
			return DurableState{}, fmt.Errorf("%w: invalid budget", ErrStateCorrupt)
		}
		for _, at := range b.Restarts {
			if at <= 0 {
				return DurableState{}, fmt.Errorf("%w: invalid restart timestamp", ErrStateCorrupt)
			}
		}
	}
	if st.SchemaVersion != durableSchemaVersion {
		return DurableState{}, fmt.Errorf("%w: schema %q", ErrStateCorrupt, st.SchemaVersion)
	}
	if st.Budgets == nil {
		st.Budgets = map[string]BudgetState{}
	}
	if st.SafeMode && st.SafeModeSince <= 0 {
		return DurableState{}, fmt.Errorf("%w: latched state without a timestamp", ErrStateCorrupt)
	}
	return st, nil
}

// atomicWriteFile writes data through a same-directory temp file with
// fsync + rename + directory fsync. On failure the previous content is
// untouched.
func atomicWriteFile(path string, data []byte) error {
	return privatefile.Write(path, data, MaxStateFileBytes)
}
