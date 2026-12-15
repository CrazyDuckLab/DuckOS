package multiwan

import (
	"testing"
	"time"
)

func TestUnifiedIdleEvaluatorCanAcceptFirstConfiguration(t *testing.T) {
	e := NewIdleEvaluator()
	if e.Topology().SchemaVersion != SchemaVersion || len(e.Topology().Groups) != 0 || len(e.Select(nil)) != 0 {
		t.Fatal("first-run evaluator fabricated a route or lost its schema")
	}
	// Reuse the same validated fixture the configured evaluator tests use.
	top, err := Build([]Group{sampleGroup()}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := e.UpdateTopology(top); err != nil {
		t.Fatal(err)
	}
	if len(e.Topology().Groups) != len(top.Groups) {
		t.Fatal("first configuration was not published")
	}
}
