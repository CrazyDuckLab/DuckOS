package agent

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/observe"
)

// HistoryPath is the Agent IPC route for the bounded metrics history.
const HistoryPath = "/agent/v1/history"

// HistoryTimeout bounds one history read. The ring is in memory and
// the read is a marshalled copy; the bound is a safety net.
const HistoryTimeout = 4 * time.Second

// HistorySampler produces one metrics point. The agent composition
// wires the real sampler; tests inject deterministic functions.
type HistorySampler func(ctx context.Context) (observe.Sample, error)

// HistoryHost owns the sampling loop and the read surface. Sampling
// never blocks reads: the ring is mutex-guarded and the sampler runs
// on its own cadence.
type HistoryHost struct {
	mu      sync.Mutex
	history *observe.History
	sampler HistorySampler
}

func NewHistoryHost(history *observe.History, sampler HistorySampler) (*HistoryHost, error) {
	if history == nil || sampler == nil {
		return nil, errors.New("history host requires a ring and a sampler")
	}
	return &HistoryHost{history: history, sampler: sampler}, nil
}

// StartSampling runs the sampler on the given cadence until ctx is
// cancelled. The interval is bounded: faster than 5 seconds would
// spend the collector budget without insight, slower than 10 minutes
// loses the shape of an outage.
func (h *HistoryHost) StartSampling(ctx context.Context, interval time.Duration) {
	if interval < 5*time.Second {
		interval = 5 * time.Second
	}
	if interval > 10*time.Minute {
		interval = 10 * time.Minute
	}
	h.runSampling(ctx, interval)
}

// runSampling is the unclamped loop; StartSampling owns the bounds
// and tests exercise the loop directly with short intervals.
func (h *HistoryHost) runSampling(ctx context.Context, interval time.Duration) {
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				h.sampleRound(ctx)
			}
		}
	}()
}

// sampleRound runs one sampler call. A failed sample is skipped, not
// fabricated: the ring records only observed points.
func (h *HistoryHost) sampleRound(ctx context.Context) {
	ctx2, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	sample, err := h.sampler(ctx2)
	if err != nil {
		return
	}
	h.history.Add(sample)
}

// ServeHTTP answers GET /agent/v1/history with the oldest-first
// samples and the dropped count.
func (h *HistoryHost) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		problem(w, 405, "method_not_allowed")
		return
	}
	if r.URL.RawQuery != "" || r.URL.ForceQuery || r.ContentLength != 0 {
		problem(w, 400, "invalid_request")
		return
	}
	if h == nil {
		problem(w, 503, "history_unavailable")
		return
	}
	samples, dropped := h.history.Snapshot()
	data, err := json.Marshal(struct {
		SchemaVersion string           `json:"schemaVersion"`
		Samples       []observe.Sample `json:"samples"`
		Dropped       uint64           `json:"dropped"`
	}{SchemaVersion: "1", Samples: samples, Dropped: dropped})
	if err != nil || len(data) > 512<<10 {
		problem(w, 503, "history_limit")
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// EnableHistory registers the history host.
func (h *Handler) EnableHistory(host *HistoryHost) {
	h.historyH = host
}
