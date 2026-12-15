package agent

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/CrazyDuckLab/DuckOS/internal/multiwan"
	"github.com/CrazyDuckLab/DuckOS/internal/sdwan"
)

type fakeQuality struct {
	m map[string]multiwan.ProbeQuality
}

func (f fakeQuality) ProbeQuality() map[string]multiwan.ProbeQuality { return f.m }

type fakeHealth struct{ m map[string]string }

func (f fakeHealth) Health(context.Context) (map[string]string, error) { return f.m, nil }

func testPolicy() sdwan.Policy {
	return sdwan.Policy{
		ID:   "policy-video",
		Name: "video calls",
		ApplicationClass: sdwan.ApplicationClass{
			Name: "video calls",
		},
		Paths: []sdwan.Path{
			{ID: "path-fiber", WAN: "wan-fiber", Cost: 10, Preference: 50},
			{ID: "path-lte", WAN: "wan-lte", Cost: 40, Preference: 10},
		},
		Weights: []sdwan.Weight{
			{Criteria: sdwan.CriterionLatency, Weight: 1},
			{Criteria: sdwan.CriterionLoss, Weight: 5},
			{Criteria: sdwan.CriterionCost, Weight: 1},
			{Criteria: sdwan.CriterionPreference, Weight: 1},
			{Criteria: sdwan.CriterionReachability, Weight: 10},
		},
	}
}

// TestSDWANHostScoresRealProbes pins the honest-scoring contract:
// scores derive from the recorded probe ring and the health verdicts;
// a WAN without probes renders "no recorded probes", never zeros; and
// the deterministic winner reflects the weighted policy.
func TestSDWANHostScoresRealProbes(t *testing.T) {
	h := NewSDWANHost(
		fakeQuality{m: map[string]multiwan.ProbeQuality{
			"wan-fiber": {Probes: 20, Failures: 0, LossPercent: 0, RTTUS: 12_000},
			"wan-lte":   {Probes: 10, Failures: 4, LossPercent: 40, RTTUS: 90_000},
		}},
		fakeHealth{m: map[string]string{"wan-fiber": "up", "wan-lte": "up"}},
	)
	if err := h.SetPolicy(testPolicy()); err != nil {
		t.Fatalf("SetPolicy: %v", err)
	}
	snap, err := h.Evaluate(context.Background())
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	if !snap.Supported || len(snap.Policies) != 1 {
		t.Fatalf("snapshot %+v", snap)
	}
	pv := snap.Policies[0]
	if len(pv.Paths) != 2 {
		t.Fatalf("paths %+v", pv.Paths)
	}
	byID := map[string]PathScoreView{}
	for _, p := range pv.Paths {
		byID[p.PathID] = p
	}
	fiber := byID["path-fiber"]
	if !fiber.Reachable || fiber.LatencyMs != 12.0 || fiber.LossPct != 0 {
		t.Fatalf("fiber = %+v", fiber)
	}
	if fiber.Brownout {
		t.Fatalf("healthy fiber must not brownout: %+v", fiber)
	}
	lte := byID["path-lte"]
	if !lte.Brownout || !strings.Contains(lte.Reason, "loss") {
		t.Fatalf("lte must brownout on loss: %+v", lte)
	}
	if pv.Selected != "path-fiber" || !fiber.Selected {
		t.Fatalf("winner = %q", pv.Selected)
	}

	// A WAN with no recorded probes is honestly unscorable.
	h2 := NewSDWANHost(fakeQuality{m: map[string]multiwan.ProbeQuality{
		"wan-fiber": {Probes: 5, LossPercent: 0, RTTUS: 10_000},
	}}, fakeHealth{m: map[string]string{"wan-fiber": "up"}})
	_ = h2.SetPolicy(testPolicy())
	snap2, _ := h2.Evaluate(context.Background())
	for _, p := range snap2.Policies[0].Paths {
		if p.PathID == "path-lte" && (!p.Brownout || p.Reason != "no recorded probes") {
			t.Fatalf("probe-less path = %+v", p)
		}
	}
	if snap2.Policies[0].Selected != "path-fiber" {
		t.Fatalf("winner with one evidence path = %q", snap2.Policies[0].Selected)
	}
}

// TestSDWANHostWithoutEvidenceIsUnavailable: no quality source, no
// fabricated snapshot.
func TestSDWANHostWithoutEvidenceIsUnavailable(t *testing.T) {
	h := NewSDWANHost(nil, nil)
	snap, err := h.Evaluate(context.Background())
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	if snap.Supported || snap.Reason == "" {
		t.Fatalf("snapshot must be honestly unsupported: %+v", snap)
	}
}

// TestSDWANIPCContract pins the agent IPC surface: GET returns the
// snapshot JSON; query/body/POST are refused.
func TestSDWANIPCContract(t *testing.T) {
	h := NewSDWANHost(fakeQuality{m: map[string]multiwan.ProbeQuality{}}, nil)
	_ = h.SetPolicy(testPolicy())
	srv := httptest.NewServer(http.HandlerFunc(h.ServeSDWAN))
	defer srv.Close()
	res, err := http.Get(srv.URL + SDWANPath)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("status %d", res.StatusCode)
	}
	req, _ := http.NewRequest(http.MethodPost, srv.URL+SDWANPath, strings.NewReader("{}"))
	res2, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res2.Body.Close()
	if res2.StatusCode != 405 {
		t.Fatalf("POST status %d, want 405", res2.StatusCode)
	}
}
