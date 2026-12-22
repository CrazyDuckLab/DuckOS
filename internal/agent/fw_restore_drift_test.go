//go:build linux

package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/CrazyDuckLab/DuckOS/internal/fwrules"
)

// Restore consumes a complete journal document, not the single-rule HTTP body.
func fwDriftDocument(t *testing.T, id string) []byte {
	t.Helper()
	doc, err := fwrules.SaveWire([]fwrules.Rule{{
		ID: id, Enabled: true, Action: "accept", Direction: "forward", Protocol: "tcp", DstPort: 8443,
	}})
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

// Exercise the same launcher and readback seam as the firewall service tests.
// Seeding via Apply gives the drift case a valid table with a different owner.
func fwDriftAdapter(t *testing.T, live string) *fwrulesAdapter {
	t.Helper()
	stage := t.TempDir()
	prev := nftClient
	nftClient = func() fwLauncherTransport { return fakeFwLauncher{stageDir: stage} }
	t.Cleanup(func() { nftClient = prev })
	a := &fwrulesAdapter{stageDir: stage}
	a.readbackFn = func(string) ([]json.RawMessage, bool, error) {
		return fwrSnapshotFromStage(stage)
	}
	if live != "" {
		doc := fwDriftDocument(t, live)
		if err := a.Apply(t.Context(), nil, doc); err != nil {
			t.Fatal(err)
		}
		if err := a.Verify(t.Context(), doc); err != nil {
			t.Fatalf("invalid initial table: %v", err)
		}
	}
	return a
}

func TestFwRestoreRefusesUnattributableDrift(t *testing.T) {
	a := fwDriftAdapter(t, "out-of-band")
	if err := a.Restore(t.Context(), fwDriftDocument(t, "r1"), fwDriftDocument(t, "r2")); err == nil || !strings.Contains(err.Error(), "unattributable") {
		t.Fatalf("an out-of-band edit must refuse the rollback, got %v", err)
	}
	if err := a.Verify(t.Context(), fwDriftDocument(t, "out-of-band")); err != nil {
		t.Fatalf("refusal changed the live table: %v", err)
	}
}

func checkFwRollback(t *testing.T, live string) {
	t.Helper()
	a := fwDriftAdapter(t, live)
	before := fwDriftDocument(t, "r1")
	if err := a.Restore(t.Context(), before, fwDriftDocument(t, "r2")); err != nil {
		t.Fatal(err)
	}
	if err := a.Verify(t.Context(), before); err != nil {
		t.Fatalf("restore did not put back the previous table: %v", err)
	}
}

func TestFwRestoreAllowsCandidateShapedTable(t *testing.T) {
	checkFwRollback(t, "r2")
}

func TestFwRestoreAllowsAbsentTable(t *testing.T) {
	checkFwRollback(t, "")
}
