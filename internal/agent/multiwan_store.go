package agent

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"sync"

	"github.com/CrazyDuckLab/DuckOS/internal/multiwan"
)

// MultiWANStore persists the multi-WAN topology to path atomically,
// following the same contract as the WAN provider store: version 1
// envelope, unknown fields refused, 0600 file, tmp+rename commit.
type MultiWANStore struct {
	mu   sync.Mutex
	path string
}

func NewMultiWANStore(path string) *MultiWANStore { return &MultiWANStore{path: path} }

func (s *MultiWANStore) Load() (multiwan.Topology, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	file, err := os.Open(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			return multiwan.Topology{}, nil
		}
		return multiwan.Topology{}, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, multiwan.MaxTotalBytes+1))
	if err != nil {
		return multiwan.Topology{}, err
	}
	if len(data) == 0 || len(data) > multiwan.MaxTotalBytes {
		return multiwan.Topology{}, errors.New("multiwan: empty or oversized store")
	}
	var doc struct {
		Version  int               `json:"version"`
		Topology multiwan.Topology `json:"topology"`
	}
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&doc); err != nil {
		return multiwan.Topology{}, err
	}
	if dec.Decode(new(any)) != io.EOF {
		return multiwan.Topology{}, errors.New("multiwan: trailing store document")
	}
	if doc.Version != 1 {
		return multiwan.Topology{}, errors.New("multiwan: unsupported store version")
	}
	if doc.Topology.SchemaVersion != multiwan.SchemaVersion {
		return multiwan.Topology{}, errors.New("multiwan: unsupported topology schema")
	}
	if len(doc.Topology.Groups) > 0 {
		if err := doc.Topology.Valid(); err != nil {
			return multiwan.Topology{}, err
		}
	}
	return doc.Topology, nil
}

func (s *MultiWANStore) Save(t multiwan.Topology) error {
	if t.SchemaVersion != multiwan.SchemaVersion {
		return errors.New("multiwan: refusing to persist unknown topology schema")
	}
	if err := t.Valid(); err != nil {
		return err
	}
	data, err := json.MarshalIndent(struct {
		Version  int               `json:"version"`
		Topology multiwan.Topology `json:"topology"`
	}{Version: 1, Topology: t}, "", "  ")
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, s.path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
