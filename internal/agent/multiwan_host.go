package agent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/multiwan"
)

// MultiWANHost is the Agent-facing entry point that owns the
// multi-WAN topology, the probe results and the per-group
// selection. The Host is intentionally read-only: it never
// mutates routing/firewall state. The Engine + Agent
// pipeline is the only place that applies a Selection.
//
// The Host is goroutine-safe: the snapshot methods are
// protected by a mutex and the Evaluator inside the
// multiwan package already serialises its own state.
type MultiWANHost struct {
	mu        sync.Mutex
	evaluator *multiwan.Evaluator
	now       func() time.Time
	store     *MultiWANStore
	applier   SelectionApplier
	monitor   *multiwan.Monitor
	// Access gates the topology mutation surface. Nil keeps the
	// surface unavailable: a host without an identity source must
	// not accept topology writes.
	Access         UPnPAccess
	readOnlyReason string
}

// SetReadOnlyReason contains an unavailable production mutation boundary.
// It does not grant privileges or silently apply unqualified network changes.
func (h *MultiWANHost) SetReadOnlyReason(reason string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.readOnlyReason = reason
}
func (h *MultiWANHost) ReadOnlyReason() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.readOnlyReason
}

// UpdateTopologyContext validates and applies a topology within the
// caller's context. Validation failures map to the typed
// multiwan.ErrTopologyInvalid so IPC layers can answer 422 without
// string matching.
func (h *MultiWANHost) UpdateTopologyContext(ctx context.Context, t multiwan.Topology) error {
	if h == nil {
		return errors.New("multiwan: host is required")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(t.Groups) > 0 {
		if err := t.Valid(); err != nil {
			return fmt.Errorf("%w: %v", multiwan.ErrTopologyInvalid, err)
		}
	}
	return h.UpdateTopology(t)
}

// NewMultiWANHost wires a default Host from a topology. The
// caller must have validated the topology with
// multiwan.Build.
func NewMultiWANHost(t multiwan.Topology) (*MultiWANHost, error) {
	e, err := multiwan.NewEvaluator(t)
	if t.SchemaVersion == multiwan.SchemaVersion && len(t.Groups) == 0 {
		e, err = multiwan.NewIdleEvaluator(), nil
	}
	if err != nil {
		return nil, err
	}
	return &MultiWANHost{evaluator: e, now: time.Now}, nil
}

// Topology returns the current topology.
func (h *MultiWANHost) Topology() multiwan.Topology {
	if h == nil {
		return multiwan.Topology{}
	}
	return h.evaluator.Topology()
}

// UpdateTopology atomically replaces the topology. When a store is
// attached the topology commits to disk first: a topology that
// cannot persist must not become authoritative, otherwise a restart
// would silently revert the operator's last change.
func (h *MultiWANHost) UpdateTopology(t multiwan.Topology) error {
	if h == nil {
		return nil
	}
	if err := t.Valid(); err != nil {
		return fmt.Errorf("%w: %v", multiwan.ErrTopologyInvalid, err)
	}
	// Serialize disk and evaluator publication across concurrent writers.
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.readOnlyReason != "" {
		return errors.New(h.readOnlyReason)
	}
	store := h.store
	if store != nil {
		if err := store.Save(t); err != nil {
			return fmt.Errorf("multiwan: persist topology: %w", err)
		}
	}
	return h.evaluator.UpdateTopology(t)
}

// RecordProbe records a probe result and returns the
// resulting per-group Selection. The method is the canonical
// write path the Agent uses after a probe round.
func (h *MultiWANHost) RecordProbe(r multiwan.ProbeResult) map[string]multiwan.Selection {
	if h == nil {
		return nil
	}
	return h.evaluator.RecordProbe(r)
}

// LastSelections returns a copy of the most recent per-group
// selection. The function is the read path the API exposes.
func (h *MultiWANHost) LastSelections() map[string]multiwan.Selection {
	if h == nil {
		return nil
	}
	return h.evaluator.LastSelections()
}

// MemberHealth returns the per-member health summary.
func (h *MultiWANHost) MemberHealth() map[string]string {
	if h == nil {
		return nil
	}
	return h.evaluator.MemberHealth()
}

// ProbeQuality exposes the rolling recorded-probe measurement
// (loss / latest RTT per member) for the multiwan payload telemetry
// and the SD-WAN scoring host. A nil host provides no evidence.
func (h *MultiWANHost) ProbeQuality() map[string]multiwan.ProbeQuality {
	if h == nil || h.evaluator == nil {
		return nil
	}
	return h.evaluator.ProbeQuality()
}

// LastProbeRTT returns the latest successful per-member round trips.
func (h *MultiWANHost) LastProbeRTT() map[string]int64 {
	if h == nil {
		return nil
	}
	return h.evaluator.LastProbeRTT()
}

// MultiWAN is the canonical read API the Agent IPC handler
// calls. The Host returns the topology, the most recent
// per-group selection and the per-member health. The Host
// never blocks on I/O: a real probe runner would update the
// evaluator from a separate goroutine.
func (h *MultiWANHost) MultiWAN(ctx context.Context) (multiwan.Topology, map[string]multiwan.Selection, map[string]string, error) {
	if h == nil {
		return multiwan.Topology{}, nil, nil, nil
	}
	if err := ctx.Err(); err != nil {
		return multiwan.Topology{}, nil, nil, err
	}
	t := h.Topology()
	sel := h.LastSelections()
	health := h.MemberHealth()
	return t, sel, health, nil
}

// SelectionApplier programs a group's private policy table with the
// selected member. The production implementation is the Linux
// MultiWANRouteApplier; tests inject fakes.
type SelectionApplier interface {
	Apply(ctx context.Context, g multiwan.Group, sel multiwan.Selection) error
}

// AttachStore wires durable topology persistence: UpdateTopology
// then commits every accepted topology to disk before it becomes
// authoritative in the evaluator.
func (h *MultiWANHost) AttachStore(store *MultiWANStore) error {
	if h == nil || store == nil {
		return errors.New("multiwan: store is required")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.store = store
	return nil
}

// AttachApplier wires route ownership: every selection change the
// monitor publishes is programmed into the group's private table.
// The applier is optional; without one the monitor still publishes
// health and selection, and route programming stays with the
// operator.
func (h *MultiWANHost) AttachApplier(applier SelectionApplier) error {
	if h == nil || applier == nil {
		return errors.New("multiwan: applier is required")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.applier = applier
	return nil
}

// StartMonitoring launches the production health monitor over the
// host's evaluator. The context cancels the monitor; the caller
// owns it. A monitor requires a probe runner; without one the
// call is refused instead of silently producing no health data.
func (h *MultiWANHost) StartMonitoring(ctx context.Context, runner multiwan.ProbeRunner) error {
	if h == nil {
		return errors.New("multiwan: host is required")
	}
	if runner == nil {
		return errors.New("multiwan: probe runner is required")
	}
	h.mu.Lock()
	if h.monitor != nil {
		h.mu.Unlock()
		return errors.New("multiwan: monitor already running")
	}
	applier := h.applier
	h.monitor = multiwan.NewMonitor(h.evaluator, boundProbeRunner{inner: runner, byKey: boundProbeInterfaces(h.evaluator.Topology())}, func(sels map[string]multiwan.Selection) {
		if applier == nil {
			return
		}
		topology := h.evaluator.Topology()
		for gid, sel := range sels {
			for _, g := range topology.Groups {
				if g.ID != gid {
					continue
				}
				actx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				if err := applier.Apply(actx, g, sel); err != nil {
					// Route programming failures must not stop the
					// monitor: the health state stays truthful and
					// the failure surfaces on the next observation.
					fmt.Fprintf(os.Stderr, "multiwan: route apply failed for group %s: %v\n", gid, err)
				}
				cancel()
			}
		}
	})
	h.monitor.Start(ctx)
	h.mu.Unlock()
	return nil
}

// boundProbeInterfaces derives the member-id-to-interface map used to
// resolve member-bound probe transports.
func boundProbeInterfaces(t multiwan.Topology) map[string]string {
	byKey := map[string]string{}
	for _, g := range t.Groups {
		ifaces := map[string]string{}
		for _, m := range g.Members {
			ifaces[m.ID] = m.InterfaceID
		}
		for _, p := range g.Probes {
			if p.Member != "" && p.Interface != "" {
				byKey[p.Member+"|"+p.Target] = p.Interface
			} else if p.Member != "" {
				if iface, ok := ifaces[p.Member]; ok {
					byKey[p.Member+"|"+p.Target] = iface
				}
			}
		}
	}
	return byKey
}

// boundProbeRunner resolves member-bound probes to their interface
// transport before the production runner sees them. Group-wide probes
// pass through untouched.
type boundProbeRunner struct {
	inner multiwan.ProbeRunner
	byKey map[string]string
}

func (r boundProbeRunner) Probe(ctx interface{ Done() <-chan struct{} }, p multiwan.Probe) multiwan.ProbeResult {
	if p.Member != "" && p.Interface == "" {
		if iface, ok := r.byKey[p.Member+"|"+p.Target]; ok {
			p.Interface = iface
		}
	}
	return r.inner.Probe(ctx, p)
}
