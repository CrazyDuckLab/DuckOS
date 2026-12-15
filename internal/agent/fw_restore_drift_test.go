//go:build linux

package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/CrazyDuckLab/DuckOS/internal/fwrules"
)

// F6 regressions: a rollback refuses to overwrite unattributable
// kernel state. The live owned table is accepted only when it matches
// the transaction's candidate or the journal's before-ruleset; an
// out-of-band edit is refused instead of silently destroyed.

func fwDriftAdapter(t *testing.T, live string) *fwrulesAdapter {
	t.Helper()
	a := &fwrulesAdapter{nftBin: "/synthetic/nft", stageDir: t.TempDir()}
	a.readbackFn = func(string) ([]json.RawMessage, bool, error) {
		if live == "" {
			return nil, true, nil
		}
		return []json.RawMessage{json.RawMessage(live)}, false, nil
	}
	return a
}

func TestFwRestoreRefusesUnattributableDrift(t *testing.T) {
	a := fwDriftAdapter(t, `[{"rule":{"family":"inet","table":"duckos_fw","chain":"fwr_input","expr":[],"handle":99,"comment":"out-of-band"}}]`)
	before := fwRuleJSON("r1")
	candidate := fwRuleJSON("r2")
	if err := a.Restore(t.Context(), before, candidate); err == nil || !strings.Contains(err.Error(), "unattributable") {
		t.Fatalf("an out-of-band edit must refuse the rollback, got %v", err)
	}
}

func TestFwRestoreAllowsCandidateShapedTable(t *testing.T) {
	// The live table carries exactly the candidate's rule → attributable.
	rules, err := fwrules.LoadWire(fwRuleJSON("r2"))
	if err != nil {
		t.Fatal(err)
	}
	_ = rules
	live := fwLiveSnapshotForRule(t)
	a := fwDriftAdapter(t, live)
	if err := a.Restore(t.Context(), fwRuleJSON("r1"), fwRuleJSON("r2")); err != nil {
		t.Fatalf("a candidate-shaped table must be restorable, got %v", err)
	}
}

// fwLiveSnapshotForRule shapes the nft JSON the way the real readback
// returns it for one enabled forward rule, so VerifySnapshot can
// attribute the live table to the candidate.
func fwLiveSnapshotForRule(t *testing.T) string {
	t.Helper()
	raw := `[{"rule":{"family":"inet","table":"duckos_fw","chain":"fwr_forward","expr":[{"match":{"op":"==","left":{"payload":{"protocol":"tcp","field":"dport"}},"right":8443}},{"statement":{"verdict":"accept"}}],"handle":7,"comment":"r2"}}]`
	return raw
}

func TestFwRestoreAllowsAbsentTable(t *testing.T) {
	a := fwDriftAdapter(t, "")
	if err := a.Restore(t.Context(), fwRuleJSON("r1"), fwRuleJSON("r2")); err != nil {
		t.Fatalf("an absent owned table needs no attribution, got %v", err)
	}
}
