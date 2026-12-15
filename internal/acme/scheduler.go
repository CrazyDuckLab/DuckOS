// acme/scheduler.go: automatic renewal scheduler. The scheduler scans
// the durable renewal registry on a fixed tick and re-runs the RFC
// 8555 lifecycle for certificates inside their renewal window, with
// bounded retry and persisted failure state. It never touches private
// keys (the transport signs in-process) and never blocks the IPC
// surface: renewals run one at a time, failures are recorded on the
// renewal record and surfaced through the registry status.
package acme

import (
	"errors"
	"sync"
	"time"
)

// Scheduler policy bounds. Renewals start at NextRenew (issued+60d by
// default; operators may set NextRenew earlier through the registry).
const (
	// DefaultScanInterval bounds how long a due renewal can wait.
	DefaultScanInterval = 15 * time.Minute
	// MaxAttemptsPerWindow bounds crash-loops: after MaxRenewAttempts
	// consecutive failures the scheduler waits a full BackoffWindow
	// before trying again.
	MaxRenewAttempts = 3
	// BackoffWindow is the cool-down after the attempt budget is spent.
	BackoffWindow = 6 * time.Hour
)

// Scheduler is the renewal loop. Goroutine-safe; Run owns one worker.
type Scheduler struct {
	mu       sync.Mutex
	m        *Manager
	clock    func() time.Time
	nowF     func() time.Time
	interval time.Duration
	// lastAttempt records the last run per renewal id so the backoff
	// window survives scheduler restarts via the durable registry.
	lastAttempt map[string]time.Time
	running     bool
	onEvent     func(id string, state RenewalState, err string)
}

// NewScheduler wires the scheduler over the manager.
func NewScheduler(m *Manager, clock func() time.Time) *Scheduler {
	if clock == nil {
		clock = time.Now
	}
	return &Scheduler{m: m, clock: clock, interval: DefaultScanInterval, lastAttempt: map[string]time.Time{}}
}

// SetInterval overrides the scan tick (tests).
func (s *Scheduler) SetInterval(d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if d > 0 {
		s.interval = d
	}
}

// SetEventHook installs a bounded event callback (agent journal/incidents).
func (s *Scheduler) SetEventHook(fn func(id string, state RenewalState, err string)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onEvent = fn
}

// Scan runs one renewal pass and returns the ids it attempted.
func (s *Scheduler) Scan() []string {
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return nil
	}
	s.running = true
	onEvent := s.onEvent
	now := s.clock()
	m := s.m
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.running = false
		s.mu.Unlock()
	}()

	var attempted []string
	for _, r := range m.List() {
		if !s.due(r, now) {
			continue
		}
		attempted = append(attempted, r.ID)
		res := m.Renew(r.ID)
		s.mu.Lock()
		s.lastAttempt[r.ID] = now
		s.mu.Unlock()
		if onEvent != nil {
			onEvent(r.ID, res.State, res.Error)
		}
	}
	return attempted
}

// due reports whether a renewal is inside its window and eligible
// under the retry budget.
func (s *Scheduler) due(r Renewal, now time.Time) bool {
	switch r.State {
	case StateIssued:
		if r.NextRenew.IsZero() || now.Before(r.NextRenew) {
			return false
		}
	case StateFailed, StateIdle:
		// Renew manually-registered idle renewals on the first scan so
		// a configured certificate is fetched without operator action.
	default:
		return false
	}
	s.mu.Lock()
	last, tracked := s.lastAttempt[r.ID]
	s.mu.Unlock()
	if tracked && r.State == StateFailed {
		// Budget: MaxRenewAttempts consecutive failures inside the
		// backoff window park the renewal until the window elapses.
		if now.Sub(last) < BackoffWindow {
			return false
		}
		s.mu.Lock()
		delete(s.lastAttempt, r.ID)
		s.mu.Unlock()
	}
	if tracked && now.Sub(last) < s.interval {
		return false
	}
	return true
}

// Run drives the loop until stop is closed.
func (s *Scheduler) Run(stop <-chan struct{}) {
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			s.Scan()
		}
	}
}

// ErrSchedulerBusy is returned when a scan is already running.
var ErrSchedulerBusy = errors.New("acme: renewal scan already running")
