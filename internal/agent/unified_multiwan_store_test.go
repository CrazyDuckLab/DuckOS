package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CrazyDuckLab/DuckOS/internal/multiwan"
)

// This file can also run with the exact production multiwan_store.go alone on
// non-Linux hosts; it needs neither the Agent's Linux adapters nor sockets.
func TestUnifiedMultiWANStoreRefusesInvalidDocuments(t *testing.T) {
	for name, data := range map[string]string{
		"empty":     "",
		"trailing":  `{"version":1,"topology":{"schemaVersion":"1","groups":[]}} {}`,
		"unknown":   `{"version":1,"topology":{"schemaVersion":"1","groups":[],"extra":true}}`,
		"oversized": strings.Repeat(" ", multiwan.MaxTotalBytes+1),
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "state.json")
			if err := os.WriteFile(path, []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := NewMultiWANStore(path).Load(); err == nil {
				t.Fatal("invalid state admitted")
			}
		})
	}
}

func TestUnifiedMultiWANStoreReadsLegacyIdleWithoutPublishingInvalidUpdate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	data := []byte(`{"version":1,"topology":{"schemaVersion":"1","groups":[]}}`)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	s := NewMultiWANStore(path)
	if top, err := s.Load(); err != nil || len(top.Groups) != 0 {
		t.Fatalf("legacy idle must be recoverable: %+v %v", top, err)
	}
	if err := s.Save(multiwan.Topology{SchemaVersion: multiwan.SchemaVersion}); err == nil {
		t.Fatal("invalid update persisted before evaluator validation")
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != string(data) {
		t.Fatal("rejected update replaced previous state")
	}
}
