package agent

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/identity"
	"github.com/CrazyDuckLab/DuckOS/internal/multiwan"
)

// serveMultiWANPut accepts a full topology replacement. The verb is
// a privileged mutation: it requires the forwarded ConfigureNetwork
// permission, a bounded body and a fully valid topology, and it
// persists the topology before it becomes authoritative.
func (h *Handler) serveMultiWANPut(w http.ResponseWriter, r *http.Request) {
	host, ok := h.multiwan.(*MultiWANHost)
	if !ok || host == nil {
		problem(w, 503, "multiwan_unavailable")
		return
	}
	if host.Access == nil {
		problem(w, 503, "multiwan_unauthorized_surface")
		return
	}
	v := r.Header.Get("Authorization")
	if len(v) < 7 || v[:7] != "Bearer " {
		problem(w, 401, "unauthorized")
		return
	}
	if _, err := host.Access.Authorize(v[7:], identity.ConfigureNetwork); err != nil {
		problem(w, 403, "forbidden")
		return
	}
	if host.ReadOnlyReason() != "" {
		problem(w, 501, "multiwan_runtime_unavailable")
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, MultiWANMaxBytes+1))
	if err != nil || len(body) > MultiWANMaxBytes {
		problem(w, 400, "invalid_request")
		return
	}
	var doc struct {
		Version  int               `json:"version"`
		Topology multiwan.Topology `json:"topology"`
	}
	dec := json.NewDecoder(strings.NewReader(string(body)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&doc); err != nil || doc.Version != 1 {
		problem(w, 400, "invalid_request")
		return
	}
	if dec.Decode(new(any)) != io.EOF {
		problem(w, 400, "invalid_request")
		return
	}
	if err := doc.Topology.Valid(); err != nil {
		problem(w, 422, "invalid_topology")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), MultiWANTimeout)
	defer cancel()
	if err := host.UpdateTopologyContext(ctx, doc.Topology); err != nil {
		if errors.Is(err, multiwan.ErrTopologyInvalid) {
			problem(w, 422, "invalid_topology")
			return
		}
		problem(w, 503, "multiwan_persist_failed")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{"status":"ok"}`))
}

const MultiWANPath = "/agent/v1/multiwan"

// MultiWANMaxBytes is the Agent IPC cap for Multi-WAN payloads.
const MultiWANMaxBytes = 80 << 10

// MultiWANTimeout is the bound the Agent places on a single
// MultiWAN call. A MultiWAN round is in-process and never
// performs I/O beyond the agent itself; the bound is a
// safety net for future plug-ins.
const MultiWANTimeout = 4 * time.Second

// MultiWANObserver is the Agent-facing source of multi-WAN
// data. The implementation owns the topology, the probe
// results and the per-group selection. The reference
// implementation is the MultiWANHost; tests can substitute
// a fake.
type MultiWANObserver interface {
	MultiWAN(ctx context.Context) (multiwan.Topology, map[string]multiwan.Selection, map[string]string, error)
}

// ServeMultiWAN is the Agent IPC handler for the MultiWAN
// surface. The handler is bounded, validated and concurrency
// capped: a single slow Observer cannot poison the rest of
// the response, and the Agent publishes the payload only
// after the implementation has confirmed the contract.
func (h *Handler) ServeMultiWAN(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPut {
		h.serveMultiWANPut(w, r)
		return
	}
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET, PUT")
		problem(w, 405, "method_not_allowed")
		return
	}
	if r.URL.RawQuery != "" || r.URL.ForceQuery || r.ContentLength != 0 || len(r.URL.Path) > len(MultiWANPath)+16 {
		problem(w, 400, "invalid_request")
		return
	}
	if !strings.HasSuffix(r.URL.Path, MultiWANPath) {
		problem(w, 404, "unknown_operation")
		return
	}
	select {
	case h.slots <- struct{}{}:
		defer func() { <-h.slots }()
	default:
		problem(w, 503, "agent_busy")
		return
	}
	host, ok := h.multiwan.(MultiWANObserver)
	if !ok || host == nil {
		problem(w, 503, "multiwan_unavailable")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), MultiWANTimeout)
	defer cancel()
	t, sel, health, err := host.MultiWAN(ctx)
	if err != nil {
		problem(w, 503, "multiwan_unavailable")
		return
	}
	if err := t.Valid(); err != nil && len(t.Groups) > 0 {
		problem(w, 503, "multiwan_invalid")
		return
	}
	payload := map[string]any{
		"topology":   t,
		"selections": sel,
		"health":     health,
	}
	// Real recorded-probe telemetry when the host exposes it: loss
	// percentage and latest RTT per member. Absent from the payload
	// when the host is the observer-only stub — never synthesized.
	if q, ok := host.(interface {
		ProbeQuality() map[string]multiwan.ProbeQuality
	}); ok {
		payload["probeQuality"] = q.ProbeQuality()
	}
	if concrete, ok := host.(*MultiWANHost); ok {
		payload["configurationAvailable"] = concrete.ReadOnlyReason() == ""
		payload["unavailableReason"] = concrete.ReadOnlyReason()
	} else {
		payload["configurationAvailable"] = false
	}
	data, err := json.Marshal(payload)
	if err != nil || len(data) > MultiWANMaxBytes {
		problem(w, 503, "multiwan_limit")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}
