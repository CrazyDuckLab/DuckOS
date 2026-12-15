package multiwan

import (
	"context"
	"sync"
	"sync/atomic"
	"time"
)

// Monitor is the production health monitor: it runs the topology's
// probes on a bounded schedule, applies hysteresis so a single lost
// reply never flaps a route, and publishes the evaluator's selection
// whenever it changes.
//
// Hysteresis contract: a probe target is reported unhealthy only
// after FailureThreshold consecutive failed rounds, and healthy again
// only after SuccessThreshold consecutive successful rounds. Probes
// run concurrently but bounded by MaxConcurrentProbes; a probe round
// never runs longer than the probe timeout plus one scheduler tick.
type Monitor struct {
	roundGeneration uint64
	evaluator       *Evaluator
	runner          ProbeRunner

	// failureThreshold / successThreshold / maxConcurrentProbes are
	// atomic configuration: writers (any time) and the round loop
	// (every round) never race. SetHysteresis and
	// SetMaxConcurrentProbes are the only writers.
	failureThreshold    atomic.Int32
	successThreshold    atomic.Int32
	maxConcurrentProbes atomic.Int32

	mu        sync.Mutex
	failures  map[string]int
	successes map[string]int
	last      map[string]Selection

	onSelection func(map[string]Selection)
}

// NewMonitor builds a Monitor over an evaluator and a runner. The
// thresholds default to 3 consecutive failures / 2 consecutive
// successes; explicit non-positive values reset to the defaults.
func NewMonitor(e *Evaluator, runner ProbeRunner, onSelection func(map[string]Selection)) *Monitor {
	m := &Monitor{
		evaluator:   e,
		runner:      runner,
		failures:    map[string]int{},
		successes:   map[string]int{},
		last:        map[string]Selection{},
		onSelection: onSelection,
	}
	m.failureThreshold.Store(3)
	m.successThreshold.Store(2)
	m.maxConcurrentProbes.Store(8)
	return m
}

// SetHysteresis configures the consecutive-failure / consecutive-
// success thresholds. Safe at any time; applies from the next round.
func (m *Monitor) SetHysteresis(failure, success int) {
	if failure <= 0 {
		failure = 3
	}
	if success <= 0 {
		success = 2
	}
	m.failureThreshold.Store(int32(failure))
	m.successThreshold.Store(int32(success))
}

// SetMaxConcurrentProbes bounds probe fan-out. Safe at any time.
func (m *Monitor) SetMaxConcurrentProbes(n int) {
	if n <= 0 || n > 32 {
		n = 8
	}
	m.maxConcurrentProbes.Store(int32(n))
}

// Start runs probe rounds on the fastest group interval until ctx is
// cancelled. It returns immediately; the caller owns the ctx.
func (m *Monitor) Start(ctx context.Context) {
	interval := minGroupInterval(m.evaluator.Topology())
	if interval <= 0 {
		interval = 10 * time.Second
	}
	if interval < time.Second {
		interval = time.Second
	}
	if interval > time.Minute {
		interval = time.Minute
	}
	go m.loop(ctx, interval)
}

func (m *Monitor) loop(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	// Probe once at start so the first selection is not delayed a
	// full interval.
	m.Round(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.Round(ctx)
		}
	}
}

// minGroupInterval returns the smallest configured group probe
// interval, or zero when the topology has no groups.
func minGroupInterval(t Topology) time.Duration {
	var min time.Duration
	for _, g := range t.Groups {
		if g.Interval <= 0 {
			continue
		}
		if min == 0 || g.Interval < min {
			min = g.Interval
		}
	}
	return min
}

// roundMu serializes rounds: a round that starts while another is
// still running would double-count hysteresis counters.
var roundMu sync.Mutex

func (m *Monitor) Round(ctx context.Context) {
	roundMu.Lock()
	defer roundMu.Unlock()
	topology, generation := m.evaluator.snapshot()
	type job struct {
		group Group
		probe Probe
	}
	jobs := make([]job, 0, len(topology.Groups)*2)
	for _, g := range topology.Groups {
		for _, p := range g.Probes {
			jobs = append(jobs, job{group: g, probe: p})
		}
	}
	if len(jobs) == 0 {
		return
	}
	sem := make(chan struct{}, int(m.maxConcurrentProbes.Load()))
	results := make([]ProbeResult, len(jobs))
	var wg sync.WaitGroup
	for i, j := range jobs {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, j job) {
			defer wg.Done()
			defer func() { <-sem }()
			results[i] = m.runner.Probe(ctx, j.probe)
			results[i].GroupID = j.group.ID
			results[i].Member = j.probe.Member
			results[i].Target = j.probe.Target
			results[i].Method = j.probe.Method
		}(i, j)
	}
	wg.Wait()

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.roundGeneration != generation {
		m.failures = map[string]int{}
		m.successes = map[string]int{}
		m.last = map[string]Selection{}
		m.roundGeneration = generation
	}
	failureThreshold := int(m.failureThreshold.Load())
	successThreshold := int(m.successThreshold.Load())
	for i, j := range jobs {
		key := j.group.ID + "/" + j.probe.Member + "/" + j.probe.Target + "/" + string(j.probe.Method)
		r := results[i]
		if r.OK {
			m.failures[key] = 0
			m.successes[key]++
			if m.successes[key] >= successThreshold {
				m.evaluator.recordProbe(r, generation)
			}
			continue
		}
		m.successes[key] = 0
		m.failures[key]++
		if m.failures[key] >= failureThreshold {
			m.evaluator.recordProbe(r, generation)
		}
	}
	if m.onSelection != nil {
		sels := m.evaluator.LastSelections()
		changed := false
		for id, sel := range sels {
			// Compare by the decision, not the timestamp: a stable
			// selection re-selected every round must not re-fire
			// the callback (that would flap downstream route
			// programming).
			if old, ok := m.last[id]; !ok || old.MemberID != sel.MemberID || old.Reason != sel.Reason {
				changed = true
			}
		}
		if changed {
			for id, sel := range sels {
				cp := sel
				m.last[id] = cp
			}
			m.onSelection(sels)
		}
	}
}
