package agent

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/observe"
)

func TestHistoryHostIPCRoundTrip(t *testing.T) {
	history := observe.NewHistory(4)
	history.Add(observe.Sample{At: 1, Ifaces: map[string]observe.IfaceCounters{"eth0": {RxBytes: 10, TxBytes: 20}}})
	history.Add(observe.Sample{At: 2, WANRTTUS: map[string]int64{"wan-1": 1234}})
	host, err := NewHistoryHost(history, func(ctx context.Context) (observe.Sample, error) {
		return observe.Sample{}, errors.New("unused")
	})
	if err != nil {
		t.Fatal(err)
	}
	h := NewHandler(&fakeObserver{})
	h.EnableHistory(host)
	req := httptest.NewRequest(http.MethodGet, HistoryPath, nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("history IPC must serve, got %d", rec.Code)
	}
	var payload struct {
		SchemaVersion string           `json:"schemaVersion"`
		Samples       []observe.Sample `json:"samples"`
		Dropped       uint64           `json:"dropped"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.SchemaVersion != "1" || len(payload.Samples) != 2 || payload.Samples[1].WANRTTUS["wan-1"] != 1234 {
		t.Fatalf("payload wrong: %+v", payload)
	}

	// POST is refused; a missing host degrades honestly.
	req2 := httptest.NewRequest(http.MethodPost, HistoryPath, nil)
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST must be refused, got %d", rec2.Code)
	}
	h2 := NewHandler(&fakeObserver{})
	req3 := httptest.NewRequest(http.MethodGet, HistoryPath, nil)
	rec3 := httptest.NewRecorder()
	h2.ServeHTTP(rec3, req3)
	if rec3.Code != http.StatusServiceUnavailable {
		t.Fatalf("missing host must be 503, got %d", rec3.Code)
	}
}

func TestHistoryHostSamplingIsBoundedAndHonest(t *testing.T) {
	history := observe.NewHistory(8)
	calls := 0
	host, err := NewHistoryHost(history, func(ctx context.Context) (observe.Sample, error) {
		calls++
		if calls == 2 {
			return observe.Sample{}, errors.New("injected sampler failure")
		}
		return observe.Sample{At: int64(calls)}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	host.runSampling(ctx, 20*time.Millisecond)
	time.Sleep(200 * time.Millisecond)
	cancel()
	// The injected failure round must be skipped, not fabricated.
	if history.Len() < 2 {
		t.Fatalf("sampling must produce rounds, got %d", history.Len())
	}
	samples, _ := history.Snapshot()
	for _, s := range samples {
		if s.At == 2 {
			t.Fatal("failed sampler round must not be recorded")
		}
	}
}

func TestNewHistoryHostRequiresDeps(t *testing.T) {
	if _, err := NewHistoryHost(nil, nil); err == nil {
		t.Fatal("nil deps must be refused")
	}
}
