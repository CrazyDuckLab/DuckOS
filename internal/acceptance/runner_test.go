package acceptance

// In-process runner tests: every registered check must pass against
// the production packages on this build, and the skip composition
// must keep OS-level scenarios honestly unclaimed.

import (
	"context"
	"errors"
	"testing"
)

func errFake(s string) error { return errors.New(s) }

func TestAllInProcessChecksPass(t *testing.T) {
	results := RunInProcess(context.Background())
	if len(results) == 0 {
		t.Fatalf("no in-process checks registered")
	}
	for _, r := range results {
		if r.Outcome != OutcomePass {
			t.Fatalf("%s: expected pass, got %s (%s)", r.ID, r.Outcome, r.Reason)
		}
	}
}

func TestInProcessRegistryConsistent(t *testing.T) {
	run := InProcessScenarios()
	if len(run) < 5 {
		t.Fatalf("expected at least 5 in-process scenarios, got %d", len(run))
	}
	for _, id := range run {
		if !IsInProcess(id) {
			t.Fatalf("%s listed but not runnable", id)
		}
	}
	// Catalog union: every runnable scenario is part of the catalog.
	catalog := map[ScenarioID]bool{}
	for _, id := range AllScenarios() {
		catalog[id] = true
	}
	for _, id := range run {
		if !catalog[id] {
			t.Fatalf("%s runnable but absent from the catalog", id)
		}
	}
}

func TestCheckInvalidCertBothWays(t *testing.T) {
	if err := checkInvalidCert(context.Background()); err != nil {
		t.Fatalf("invalid-cert check: %v", err)
	}
}

func TestCheckOverlappingNetworksBothWays(t *testing.T) {
	if err := checkOverlappingNetworks(context.Background()); err != nil {
		t.Fatalf("overlap check: %v", err)
	}
}

func TestCheckFutureSchemaRefused(t *testing.T) {
	if err := checkFutureSchemaRefused(context.Background()); err != nil {
		t.Fatalf("future-schema check: %v", err)
	}
}

func TestCheckXrayMatrix(t *testing.T) {
	if err := checkXrayDomainValidation(context.Background()); err != nil {
		t.Fatalf("xray matrix check: %v", err)
	}
	if err := checkXrayUserValidation(context.Background()); err != nil {
		t.Fatalf("xray user check: %v", err)
	}
}

func TestRunOneFailsHonestly(t *testing.T) {
	res := runOne(context.Background(), ScenarioWANReplacement, func(ctx context.Context) error {
		return errFake("kernel surface unreachable")
	})
	if res.Outcome != OutcomeFail || res.Reason == "" {
		t.Fatalf("failure must be reported honestly: %+v", res)
	}
}
