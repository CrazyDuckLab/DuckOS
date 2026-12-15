package engine

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestEngine_MultiWAN_ForwardsProbeQuality pins the telemetry wire:
// the agent's recorded-probe map (loss / latest RTT per member) must
// survive the Engine decode instead of being dropped, so the public
// /api/v1/multiwan payload can carry it to the dashboard.
func TestEngine_MultiWAN_ForwardsProbeQuality(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"topology": {"schemaVersion": "1", "groups": []},
			"selections": {},
			"health": {"wan-1": "up"},
			"probeQuality": {
				"wan-1": {"probes": 20, "failures": 4, "lossPercent": 20, "rttUs": 12340},
				"wan-2": {"probes": 18, "failures": 0, "lossPercent": 0, "rttUs": 850}
			}
		}`))
	}))
	defer srv.Close()

	e := newEngineForTest(t, srv)
	e.client.Transport = redirectHost(srv.URL)

	_, _, _, quality, err := e.MultiWAN(context.Background())
	if err != nil {
		t.Fatalf("MultiWAN: %v", err)
	}
	if len(quality) != 2 {
		t.Fatalf("quality entries = %d, want 2 (%v)", len(quality), quality)
	}
	q := quality["wan-1"]
	if q.LossPercent != 20 || q.RTTUS != 12340 || q.Probes != 20 || q.Failures != 4 {
		t.Fatalf("wan-1 quality %+v", q)
	}
	if quality["wan-2"].LossPercent != 0 || quality["wan-2"].RTTUS != 850 {
		t.Fatalf("wan-2 quality %+v", quality["wan-2"])
	}
}

// TestEngine_MultiWAN_AbsentQualityStaysNil: an observer-only host
// payload without probeQuality decodes to an empty map — callers
// must treat that as "no telemetry", never synthesize zeros.
func TestEngine_MultiWAN_AbsentQualityStaysNil(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"topology": {"schemaVersion": "1", "groups": []}, "selections": {}, "health": {}}`))
	}))
	defer srv.Close()

	e := newEngineForTest(t, srv)
	e.client.Transport = redirectHost(srv.URL)

	_, _, health, quality, err := e.MultiWAN(context.Background())
	if err != nil {
		t.Fatalf("MultiWAN: %v", err)
	}
	if len(quality) != 0 {
		t.Fatalf("quality = %v, want empty", quality)
	}
	if _, ok := health["wan-1"]; ok {
		t.Fatalf("unexpected health entries %v", health)
	}
}
