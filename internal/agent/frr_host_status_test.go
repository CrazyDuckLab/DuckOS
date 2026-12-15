package agent

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/safeapply"
	"github.com/CrazyDuckLab/DuckOS/internal/state"
)

// The FRR status document must carry the authoritative current config
// (additive `config` field): the dashboard's peer editor merges a
// single-neighbor edit into it before the apply, because the apply
// channel serializes the body as a FULL candidate. Independent
// witness: outputs/codex-handoff-876b4bb/bgp-edit-preserve.test.ts
// (REPORT finding 4 — a two-neighbor config was reduced to the edited
// neighbor and confirmed live).
func TestFRRStatusCarriesCurrentConfig(t *testing.T) {
	dir := privateTempDir(t)
	cfg := json.RawMessage(`{"daemons":["zebra","bgpd"],"bgp":[{"name":"edge","localAS":65100,"neighbors":[{"address":"192.0.2.2","remoteAS":65200},{"address":"192.0.2.3","remoteAS":65300}]}]}`)
	s, err := state.Open(dir, json.RawMessage(`{"version":1}`), func(json.RawMessage) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	rev := state.Revision{
		// The revision ID is the SHA-256 digest of the config bytes
		// (the store validates digest(config) == ID).
		ID:        fmt.Sprintf("%x", sha256.Sum256(cfg)),
		Config:    cfg,
		Actor:     "test",
		Reason:    "seed",
		CreatedAt: time.Now(),
	}
	if err := s.SeedCurrent(rev); err != nil {
		t.Fatal(err)
	}
	ctrl, err := safeapply.Open(s, stubSafeApplyAdapter{})
	if err != nil {
		t.Fatal(err)
	}
	defer ctrl.Close()
	h := &FRRHost{}
	h.SetTransaction(ctrl)
	out := h.withTransaction([]byte(`{"version":1}`))
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(out, &doc); err != nil {
		t.Fatal(err)
	}
	raw, ok := doc["config"]
	if !ok {
		t.Fatalf("status document carries no config field: %s", string(out))
	}
	if !strings.Contains(string(raw), "192.0.2.3") {
		t.Fatalf("config field lost the second neighbor: %s", string(raw))
	}
	if !strings.Contains(string(doc["transaction"]), `"wired":true`) {
		t.Fatalf("transaction snapshot missing: %s", string(doc["transaction"]))
	}
}

// The config field mirrors the stored current VERBATIM — even the
// placeholder baseline carries it, so the dashboard merge sees the real
// state and refuses an edit against a config without a BGP section
// instead of replacing it from defaults.
func TestFRRStatusConfigMirrorsStoredCurrent(t *testing.T) {
	dir := privateTempDir(t)
	s, err := state.Open(dir, json.RawMessage(`{"version":1}`), func(json.RawMessage) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctrl, err := safeapply.Open(s, stubSafeApplyAdapter{})
	if err != nil {
		t.Fatal(err)
	}
	defer ctrl.Close()
	h := &FRRHost{}
	h.SetTransaction(ctrl)
	out := h.withTransaction([]byte(`{"version":1}`))
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(out, &doc); err != nil {
		t.Fatal(err)
	}
	if string(doc["config"]) != `{"version":1}` {
		t.Fatalf("config field must mirror the stored current verbatim: %s", string(doc["config"]))
	}
}

// stubSafeApplyAdapter is the no-op adapter for status-only controllers.
type stubSafeApplyAdapter struct{}

func (stubSafeApplyAdapter) Preflight(context.Context, json.RawMessage, json.RawMessage) error {
	return nil
}
func (stubSafeApplyAdapter) Apply(context.Context, json.RawMessage, json.RawMessage) error {
	return nil
}
func (stubSafeApplyAdapter) Verify(context.Context, json.RawMessage) error {
	return nil
}
func (stubSafeApplyAdapter) Restore(context.Context, json.RawMessage, json.RawMessage) error {
	return nil
}

// The public read surface must NOT carry the neighbor password: the
// status document is Observe-scoped, and the FRR neighbor DTO supports
// the secret field (independent witness: REPORT finding 3 — the status
// returned the stored configuration verbatim). The scrub is an
// explicit field policy; the stored journal keeps the secret server-
// side for the apply channel.
func TestFRRStatusScrubbsNeighborPassword(t *testing.T) {
	dir := privateTempDir(t)
	cfg := json.RawMessage(`{"daemons":["zebra","bgpd"],"bgp":[{"name":"edge","localAS":65100,"neighbors":[{"address":"192.0.2.2","remoteAS":65200,"password":"md5-secret-value"}]}]}`)
	s, err := state.Open(dir, json.RawMessage(`{"version":1}`), func(json.RawMessage) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	rev := state.Revision{
		ID:        fmt.Sprintf("%x", sha256.Sum256(cfg)),
		Config:    cfg,
		Actor:     "test",
		Reason:    "seed",
		CreatedAt: time.Now(),
	}
	if err := s.SeedCurrent(rev); err != nil {
		t.Fatal(err)
	}
	ctrl, err := safeapply.Open(s, stubSafeApplyAdapter{})
	if err != nil {
		t.Fatal(err)
	}
	defer ctrl.Close()
	h := &FRRHost{}
	h.SetTransaction(ctrl)
	out := h.withTransaction([]byte(`{"version":1}`))
	if strings.Contains(string(out), "md5-secret-value") {
		t.Fatalf("the public status carries the neighbor secret: %s", out)
	}
	if !strings.Contains(string(out), `"192.0.2.2"`) {
		t.Fatalf("the neighbor itself must stay visible: %s", out)
	}
}
