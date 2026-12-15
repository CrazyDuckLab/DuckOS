// agent/sdwan_host.go: the SD-WAN path-quality host.
//
// The host is a scoring layer OVER the real recorded probes the
// multiwan evaluator already measures — it never fabricates latency,
// loss or health, and it never owns authoritative routing state (the
// multiwan topology and the route launcher remain the only
// authoritative selection). Per registered sdwan policy it scores
// every path from the live probe quality, detects brownouts and
// reports which path currently wins, so the dashboard shows path
// quality that reflects actual recorded traffic evidence.
package agent

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/multiwan"
	"github.com/CrazyDuckLab/DuckOS/internal/sdwan"
)

// SDWANPath is the Agent IPC route for the SD-WAN surface.
const SDWANPath = "/agent/v1/sdwan"

// SDWANTimeout bounds one scoring pass.
const SDWANTimeout = 3 * time.Second

// Default thresholds mirror the documented defaults; a policy may
// override them per policy id through SetThresholds.
const (
	DefaultLatencyThresholdMs = 150.0
	DefaultJitterThresholdMs  = 30.0
	DefaultLossThresholdPct   = 5.0
)

// QualityProbe is the recorded-probe evidence the host consumes. It
// mirrors multiwan.ProbeQuality so tests can substitute fakes.
type QualityProbe struct {
	Probes      int   `json:"probes"`
	Failures    int   `json:"failures"`
	LossPercent int   `json:"lossPercent"`
	RTTUS       int64 `json:"rttUs"`
}

// QualitySource supplies the live recorded-probe evidence.
type QualitySource interface {
	ProbeQuality() map[string]multiwan.ProbeQuality
}

// HealthSource supplies the per-WAN health verdicts (up/down/…).
type HealthSource interface {
	Health(ctx context.Context) (map[string]string, error)
}

// SDWANHost scores registered policies against live probe evidence.
type SDWANHost struct {
	mu       sync.Mutex
	policies map[string]sdwan.Policy
	quality  QualitySource
	health   HealthSource
	// thresholds per policy id (empty id = defaults).
	latencyMs, jitterMs, lossPct map[string]float64
	now                          func() time.Time
}

// NewSDWANHost wires the host. A nil quality source keeps the host
// honestly unavailable (no fabricated evidence).
func NewSDWANHost(quality QualitySource, health HealthSource) *SDWANHost {
	return &SDWANHost{
		policies:  map[string]sdwan.Policy{},
		quality:   quality,
		health:    health,
		latencyMs: map[string]float64{},
		jitterMs:  map[string]float64{},
		lossPct:   map[string]float64{},
		now:       time.Now,
	}
}

// SetPolicy registers or replaces a policy. Invalid policies are
// refused.
func (h *SDWANHost) SetPolicy(p sdwan.Policy) error {
	if err := p.Valid(); err != nil {
		return err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.policies[p.ID] = p
	return nil
}

// RemovePolicy drops a policy.
func (h *SDWANHost) RemovePolicy(id string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.policies, id)
	delete(h.latencyMs, id)
	delete(h.jitterMs, id)
	delete(h.lossPct, id)
}

// SetThresholds overrides the brownout thresholds for one policy.
func (h *SDWANHost) SetThresholds(policyID string, latencyMs, jitterMs, lossPct float64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.latencyMs[policyID] = latencyMs
	h.jitterMs[policyID] = jitterMs
	h.lossPct[policyID] = lossPct
}

// PathScoreView is one scored path in the snapshot.
type PathScoreView struct {
	PathID    string  `json:"pathId"`
	WAN       string  `json:"wan"`
	LatencyMs float64 `json:"latencyMs"`
	JitterMs  float64 `json:"jitterMs"`
	LossPct   float64 `json:"lossPct"`
	Reachable bool    `json:"reachable"`
	Score     float64 `json:"score"`
	Brownout  bool    `json:"brownout"`
	Reason    string  `json:"reason,omitempty"`
	Selected  bool    `json:"selected"`
	Evidence  string  `json:"evidence,omitempty"`
}

// PolicyView is one scored policy in the snapshot.
type PolicyView struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Paths     []PathScoreView `json:"paths"`
	Selected  string          `json:"selected,omitempty"`
	Threshold struct {
		LatencyMs float64 `json:"latencyMs"`
		JitterMs  float64 `json:"jitterMs"`
		LossPct   float64 `json:"lossPct"`
	} `json:"thresholds"`
}

// Snapshot is the read-only IPC payload.
type Snapshot struct {
	SchemaVersion int          `json:"schemaVersion"`
	ObservedAt    time.Time    `json:"observedAt"`
	Supported     bool         `json:"supported"`
	Reason        string       `json:"reason,omitempty"`
	Policies      []PolicyView `json:"policies"`
}

// Evaluate scores every policy from the live evidence.
func (h *SDWANHost) Evaluate(ctx context.Context) (Snapshot, error) {
	snap := Snapshot{SchemaVersion: 1, ObservedAt: h.now().UTC()}
	if h == nil || h.quality == nil {
		snap.Reason = "no recorded-probe source is wired"
		return snap, nil
	}
	quality := h.quality.ProbeQuality()
	health := map[string]string{}
	if h.health != nil {
		hctx, cancel := context.WithTimeout(ctx, SDWANTimeout)
		defer cancel()
		if m, err := h.health.Health(hctx); err == nil {
			health = m
		}
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	ids := make([]string, 0, len(h.policies))
	for id := range h.policies {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		p := h.policies[id]
		latTh := DefaultLatencyThresholdMs
		jitTh := DefaultJitterThresholdMs
		lossTh := DefaultLossThresholdPct
		if v, ok := h.latencyMs[id]; ok {
			latTh = v
		}
		if v, ok := h.jitterMs[id]; ok {
			jitTh = v
		}
		if v, ok := h.lossPct[id]; ok {
			lossTh = v
		}
		pv := PolicyView{ID: p.ID, Name: p.Name}
		pv.Threshold.LatencyMs = latTh
		pv.Threshold.JitterMs = jitTh
		pv.Threshold.LossPct = lossTh

		scores := map[string]sdwan.PathScore{}
		for _, path := range p.Paths {
			ps := sdwan.PathScore{
				PathID:     path.ID,
				Cost:       path.Cost,
				Preference: path.Preference,
			}
			q, ok := quality[path.WAN]
			if !ok || q.Probes == 0 {
				// No recorded evidence for this WAN: honestly
				// unreachable-for-scoring, never synthesized.
				ps.Reachable = false
				scores[path.ID] = ps
				pv.Paths = append(pv.Paths, PathScoreView{
					PathID: path.ID, WAN: path.WAN, Reachable: false,
					Brownout: true, Reason: "no recorded probes",
					Evidence: "probes=0",
				})
				continue
			}
			ps.LatencyMs = float64(q.RTTUS) / 1000.0
			ps.LossPct = float64(q.LossPercent)
			hn := health[path.WAN]
			ps.Reachable = hn == "" || hn == "up"
			if !ps.Reachable {
				ps.LossPct = 100
			}
			scores[path.ID] = ps
			b := sdwan.DetectBrownout(ps, latTh, jitTh, lossTh)
			pv.Paths = append(pv.Paths, PathScoreView{
				PathID:    path.ID,
				WAN:       path.WAN,
				LatencyMs: ps.LatencyMs,
				LossPct:   ps.LossPct,
				Reachable: ps.Reachable,
				Brownout:  b.Brownout,
				Reason:    b.Reason,
				Evidence:  "probes=" + strconv.Itoa(q.Probes),
			})
		}
		// Winner: the deterministic best path from the policy scorer.
		winner, winnerScore := sdwan.Score(p, scores)
		pv.Selected = winner
		for i := range pv.Paths {
			pv.Paths[i].Score = winnerScore
			pv.Paths[i].Selected = pv.Paths[i].PathID == winner
		}
		snap.Policies = append(snap.Policies, pv)
	}
	snap.Supported = true
	return snap, nil
}

// ServeSDWAN answers GET /agent/v1/sdwan with the scored snapshot.
func (h *SDWANHost) ServeSDWAN(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		problem(w, 405, "method_not_allowed")
		return
	}
	if r.URL.RawQuery != "" || r.ContentLength != 0 {
		problem(w, 400, "invalid_request")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), SDWANTimeout)
	defer cancel()
	snap, err := h.Evaluate(ctx)
	if err != nil {
		problem(w, 503, "sdwan_limit")
		return
	}
	data, err := json.Marshal(snap)
	if err != nil || len(data) > 256<<10 {
		problem(w, 503, "sdwan_limit")
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}
