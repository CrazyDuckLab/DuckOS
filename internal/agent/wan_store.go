// wan_store.go: the durable provider list (JSON document). Portable —
// no Linux-only dependencies — so the durability regressions run on
// every host. The staged provider list (including vault PasswordRef
// bindings) rides the canonical privatefile contract: tmp + fsync +
// atomic rename, and an unconfirmable directory sync is surfaced as
// persist.ErrUncertain instead of a silent success (UR-005).
package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"

	"github.com/CrazyDuckLab/DuckOS/internal/persist"
	"github.com/CrazyDuckLab/DuckOS/internal/privatefile"
	"github.com/CrazyDuckLab/DuckOS/internal/wan"
)

// wanStoreWrite is the durable-write seam (injectable I/O faults for
// the unit regressions; production always uses privatefile.Write).
var wanStoreWrite = privatefile.Write

// WanStore is the durable provider list (JSON file).
type WanStore struct {
	mu        sync.Mutex
	path      string
	uncertain error
}

// NewWanStore persists providers to path atomically.
func NewWanStore(path string) *WanStore { return &WanStore{path: path} }

func (s *WanStore) Load() ([]wan.Provider, error) {
	data, err := os.ReadFile(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var doc struct {
		Version   int            `json:"version"`
		Providers []wan.Provider `json:"providers"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	if doc.Version != 1 {
		return nil, errors.New("wan: unsupported store version")
	}
	for _, p := range doc.Providers {
		if err := wan.ValidProviderComplete(p); err != nil {
			return nil, err
		}
	}
	return doc.Providers, nil
}

func (s *WanStore) Save(providers []wan.Provider) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.uncertain != nil {
		return fmt.Errorf("wan: previous durable outcome is uncertain; reconcile the store before further mutations: %w", s.uncertain)
	}
	data, err := json.MarshalIndent(struct {
		Version   int            `json:"version"`
		Providers []wan.Provider `json:"providers"`
	}{Version: 1, Providers: providers}, "", "  ")
	if err != nil {
		return err
	}
	err = wanStoreWrite(s.path, append(data, '\n'), 64<<10)
	if errors.Is(err, persist.ErrUncertain) {
		// The rename applied: memory and disk may agree or not. The
		// latch keeps memory from blindly continuing over an unknown
		// durable state until Reconcile proves the document reads back.
		s.uncertain = err
	}
	return err
}

// Uncertain reports a previous save whose directory durability could
// not be confirmed: the rename applied, so the on-disk plan is probably
// the new one, but the operation ended in an unknown state. Blind
// follow-up mutations are refused until Reconcile proves the on-disk
// state reads back.
func (s *WanStore) Uncertain() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.uncertain
}

// Reconcile proves the durable document still reads back and clears
// the uncertainty latch.
func (s *WanStore) Reconcile() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.Load(); err != nil {
		return fmt.Errorf("wan: reconcile failed: %w", err)
	}
	s.uncertain = nil
	return nil
}
