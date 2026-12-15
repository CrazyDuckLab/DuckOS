// Package watchdog owns operational self-recovery: bounded health
// checks over the router's own services, a bounded restart policy
// with exponential backoff, and an explicit Safe Mode latch.
//
// The watchdog never reboots the host and never disables a security
// policy to "restore connectivity". When restart budget is exhausted
// it latches Safe Mode and stops touching services: the operator (or
// the upgrade supervisor) owns recovery from there.
package watchdog

import (
	"context"
	"errors"
	"github.com/CrazyDuckLab/DuckOS/internal/privatefile"
	"os"
	"sync"
	"time"
)

// Target is one health check. Name must be stable; Check reports nil
// for healthy.
type Target interface {
	Name() string
	Check(ctx context.Context) error
}

// Restarter is a service the watchdog may restart, bounded. The
// context bounds one restart attempt.
type Restarter interface {
	Target
	Restart(ctx context.Context) error
}

// Policy bounds the restart behavior per target.
type Policy struct {
	// MaxRestarts is the restart budget inside Window. Reaching it
	// latches Safe Mode.
	MaxRestarts int
	Window      time.Duration
	// BackoffBase / BackoffMax bound the exponential delay between
	// restarts.
	BackoffBase time.Duration
	BackoffMax  time.Duration
}

func (p Policy) normalized() Policy {
	if p.MaxRestarts <= 0 {
		p.MaxRestarts = 3
	}
	if p.Window <= 0 {
		p.Window = 10 * time.Minute
	}
	if p.BackoffBase <= 0 {
		p.BackoffBase = time.Second
	}
	if p.BackoffMax <= 0 {
		p.BackoffMax = time.Minute
	}
	return p
}

// Status is one target's observed state.
type Status struct {
	Name        string    `json:"name"`
	Healthy     bool      `json:"healthy"`
	LastError   string    `json:"lastError,omitempty"`
	Restarts    int       `json:"restarts"`
	NextBackoff string    `json:"nextBackoff,omitempty"`
	CheckedAt   time.Time `json:"checkedAt"`
}

// Report is the read model.
type Report struct {
	SchemaVersion  string    `json:"schemaVersion"`
	SafeMode       bool      `json:"safeMode"`
	SafeModeSince  time.Time `json:"safeModeSince,omitempty"`
	SafeModeReason string    `json:"safeModeReason,omitempty"`
	Targets        []Status  `json:"targets"`
	// Durable surfaces the persistence boundary to the operator: a
	// non-empty PersistError means the latch/budgets live in memory
	// only until it clears.
	DurableStatePath string `json:"durableStatePath,omitempty"`
	PersistError     string `json:"persistError,omitempty"`
}

const schemaVersion = "1"

// Watchdog runs the check/restart loop.
type Watchdog struct {
	roundMu  sync.Mutex
	mu       sync.Mutex
	policy   Policy
	targets  []Target
	status   map[string]*Status
	history  map[string][]time.Time // restart timestamps per target
	safe     bool
	safeAt   time.Time
	safeWhy  string
	interval time.Duration
	now      func() time.Time
	// durable is the persistence boundary. Nil keeps the historical
	// in-memory behavior (tests); production wiring always sets it.
	durable      string // state directory; empty = no persistence
	persistError string
}

func New(policy Policy, interval time.Duration, targets ...Target) *Watchdog {
	if interval <= 0 {
		interval = 15 * time.Second
	}
	if interval < 5*time.Second {
		interval = 5 * time.Second
	}
	if interval > time.Minute {
		interval = time.Minute
	}
	w := &Watchdog{
		policy:   policy.normalized(),
		targets:  targets,
		status:   map[string]*Status{},
		history:  map[string][]time.Time{},
		interval: interval,
		now:      time.Now,
	}
	for _, t := range targets {
		w.status[t.Name()] = &Status{Name: t.Name(), CheckedAt: w.now()}
	}
	return w
}

// NewDurable builds a watchdog whose latch and restart budgets are
// durable across Agent restarts and host reboots.
//
// Recovery rules:
//   - A latched Safe Mode stays latched (operator exit is the only
//     path out — a crash cannot clear it).
//   - Restart budgets restore with their timestamps; the policy window
//     prunes them on the next save, so a budget spent before a reboot
//     still counts inside the window.
//   - A corrupt state file never starts permissive: the watchdog
//     latches Safe Mode with an explicit reason and refuses to
//     overwrite the evidence until an operator exits Safe Mode.
func NewDurable(policy Policy, interval time.Duration, stateDir string, targets ...Target) *Watchdog {
	w := New(policy, interval, targets...)
	w.durable = stateDir
	if stateDir == "" {
		w.safe = true
		w.safeAt = w.now()
		w.safeWhy = "watchdog state directory is not wired"
		w.persistError = w.safeWhy
		return w
	}
	if err := privatefile.Directory(stateDir); err != nil {
		w.safe = true
		w.safeAt = w.now()
		w.safeWhy = "watchdog state directory is unavailable"
		w.persistError = w.safeWhy
		return w
	}
	st, err := LoadState(stateDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			// First boot with this build: nothing to restore.
			return w
		}
		if errors.Is(err, ErrStateCorrupt) {
			// Fail closed: adopt the most conservative state and
			// keep the corrupt file as evidence.
			w.safe = true
			w.safeAt = time.Now().UTC()
			w.safeWhy = boundedReasonString("durable watchdog state is corrupt; safe mode latched (refusing permissive start)")
			w.persistError = "durable state corrupt; not overwritten"
			return w
		}
		w.safe = true
		w.safeAt = w.now()
		w.safeWhy = "durable watchdog state is unreadable; safe mode latched"
		w.persistError = boundedReasonString("durable state unreadable: " + err.Error())
		return w
	}
	if st.SafeMode {
		w.safe = true
		w.safeAt = time.Unix(st.SafeModeSince, 0).UTC()
		w.safeWhy = boundedReasonString(st.SafeModeReason)
	}
	for name, b := range st.Budgets {
		hist := make([]time.Time, 0, len(b.Restarts))
		for _, at := range b.Restarts {
			hist = append(hist, time.Unix(at, 0).UTC())
		}
		w.history[name] = hist
		if st, ok := w.status[name]; ok {
			st.Restarts = len(hist)
		}
	}
	return w
}

// persist writes the decision state through the store. Failures are
// bounded into the report; they never panic the loop and never reset
// the in-memory decisions.
// Caller holds mu (or has not published the constructor yet).
func (w *Watchdog) persist() error {
	if w.durable == "" {
		return nil
	}
	st := DurableState{
		SchemaVersion: durableSchemaVersion,
		SafeMode:      w.safe,
		Budgets:       map[string]BudgetState{},
	}
	if w.safe {
		st.SafeModeSince = w.safeAt.Unix()
		st.SafeModeReason = w.safeWhy
	}
	for name, hist := range w.history {
		b := BudgetState{Restarts: make([]int64, 0, len(hist))}
		for _, at := range hist {
			b.Restarts = append(b.Restarts, at.Unix())
		}
		st.Budgets[name] = b
	}
	if err := SaveState(w.durable, st, w.policy.Window, w.now()); err != nil {
		w.persistError = boundedReasonString("durable save failed: " + err.Error())
		w.safe = true
		if w.safeAt.IsZero() {
			w.safeAt = w.now()
		}
		w.safeWhy = "durable watchdog save failed; restarts suspended"
		return err
	}
	w.persistError = ""
	return nil
}

// Run drives the loop until ctx is cancelled. Errors from individual
// checks degrade that target only.
func (w *Watchdog) Run(ctx context.Context) {
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			w.Round(ctx)
		}
	}
}

// Round checks every target once and applies the restart policy to
// failing Restarters. Safe Mode short-circuits restarts entirely.
func (w *Watchdog) Round(ctx context.Context) {
	w.roundMu.Lock()
	defer w.roundMu.Unlock()
	for _, t := range w.targetsSnapshot() {
		checkCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		err := t.Check(checkCtx)
		cancel()
		w.record(t.Name(), err)
		if err == nil {
			continue
		}
		r, isRestarter := t.(Restarter)
		if !isRestarter || ctx.Err() != nil {
			continue
		}
		w.mu.Lock()
		if w.safe {
			w.mu.Unlock()
			continue
		}
		// Budget exhaustion latches before the backoff check: a spent
		// budget must latch on the next failing round even while the
		// backoff timer would otherwise defer the decision. Deferring
		// the latch leaves a crash-looping service neither restarted
		// nor reported for up to one full round interval.
		if len(w.recentRestarts(t.Name(), w.now())) >= w.policy.MaxRestarts {
			w.safe = true
			w.safeAt = w.now()
			w.safeWhy = "restart budget exhausted for " + t.Name()
			_ = w.persist()
			w.mu.Unlock()
			continue
		}
		if w.nextBackoff(t.Name(), w.now()) > 0 {
			w.mu.Unlock()
			continue
		}
		// Reserve and durably acknowledge the attempt BEFORE the side effect.
		// A crash after reservation may conservatively consume one attempt.
		now := w.now()
		w.history[t.Name()] = append(w.history[t.Name()], now)
		st := w.statusFor(t.Name())
		st.Restarts = len(w.recentRestarts(t.Name(), now))
		st.NextBackoff = w.nextBackoff(t.Name(), now).String()
		if err := w.persist(); err != nil {
			w.mu.Unlock()
			continue
		}
		w.mu.Unlock()
		rctx, rcancel := context.WithTimeout(ctx, 30*time.Second)
		rerr := r.Restart(rctx)
		rcancel()
		if rerr != nil {
			w.mu.Lock()
			w.statusFor(t.Name()).LastError = boundedReason(rerr)
			w.mu.Unlock()
		}

	}
}

func (w *Watchdog) targetsSnapshot() []Target {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]Target(nil), w.targets...)
}

func (w *Watchdog) record(name string, err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	st := w.statusFor(name)
	st.Healthy = err == nil
	st.LastError = ""
	if err != nil {
		st.LastError = boundedReason(err)
	}
	st.CheckedAt = w.now()
}

func (w *Watchdog) recordRestart(name string, err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	st := w.statusFor(name)
	now := w.now()
	w.history[name] = append(w.history[name], now)
	st.Restarts = len(w.recentRestarts(name, now))
	if err != nil {
		st.LastError = boundedReason(err)
	}
	st.NextBackoff = w.nextBackoff(name, now).String()
}

// budgetExhausted reports whether the target spent its restart budget
// inside the policy window.
func (w *Watchdog) budgetExhausted(name string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.recentRestarts(name, w.now())) >= w.policy.MaxRestarts
}

// backoffLeft reports the remaining delay before the next restart is
// allowed.
func (w *Watchdog) backoffLeft(name string) time.Duration {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.nextBackoff(name, w.now())
}

// nextBackoff computes the exponential delay after the recorded
// restarts, bounded by BackoffMax. No restarts means no delay.
func (w *Watchdog) nextBackoff(name string, now time.Time) time.Duration {
	recent := w.recentRestarts(name, now)
	if len(recent) == 0 {
		return 0
	}
	delay := w.policy.BackoffBase << (len(recent) - 1)
	if delay > w.policy.BackoffMax || delay <= 0 {
		delay = w.policy.BackoffMax
	}
	last := recent[len(recent)-1]
	if left := last.Add(delay).Sub(now); left > 0 {
		return left
	}
	return 0
}

// recentRestarts prunes history outside the window and returns the
// in-window restarts. Caller holds the mutex.
func (w *Watchdog) recentRestarts(name string, now time.Time) []time.Time {
	cutoff := now.Add(-w.policy.Window)
	kept := w.history[name][:0]
	for _, at := range w.history[name] {
		if at.After(cutoff) {
			kept = append(kept, at)
		}
	}
	w.history[name] = kept
	return kept
}

// latchSafeMode engages Safe Mode. Idempotent; the first reason and
// timestamp stick.
func (w *Watchdog) latchSafeMode(reason string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.safe {
		return
	}
	w.safe = true
	w.safeAt = w.now()
	w.safeWhy = boundedReasonString(reason)
	w.persist()
}

// ExitSafeMode is the explicit operator action. It clears the latch
// and resets restart budgets so recovery can proceed under operator
// supervision.
func (w *Watchdog) ExitSafeMode() error {
	w.roundMu.Lock()
	defer w.roundMu.Unlock()
	w.mu.Lock()
	defer w.mu.Unlock()
	w.safe = false
	w.safeAt = time.Time{}
	w.safeWhy = ""
	w.history = map[string][]time.Time{}
	for _, st := range w.status {
		st.Restarts = 0
		st.NextBackoff = ""
	}
	// The operator's exit is durable: a crash right after must not
	// resurrect the latch.
	return w.persist()
}

// SafeMode reports the latch state.
func (w *Watchdog) SafeMode() (bool, time.Time, string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.safe, w.safeAt, w.safeWhy
}

// Report returns the read model, sorted by target name.
func (w *Watchdog) Report() Report {
	w.mu.Lock()
	defer w.mu.Unlock()
	rep := Report{SchemaVersion: schemaVersion, SafeMode: w.safe, SafeModeSince: w.safeAt, SafeModeReason: w.safeWhy, Targets: []Status{}}
	if w.durable != "" {
		rep.DurableStatePath = StatePath(w.durable)
		rep.PersistError = w.persistError
	}
	for _, st := range w.status {
		rep.Targets = append(rep.Targets, *st)
	}
	sortStatuses(rep.Targets)
	return rep
}

func (w *Watchdog) statusFor(name string) *Status {
	st, ok := w.status[name]
	if !ok {
		st = &Status{Name: name}
		w.status[name] = st
	}
	return st
}

func boundedReason(err error) string { return boundedReasonString(err.Error()) }

func boundedReasonString(s string) string {
	if len(s) > 200 {
		s = s[:200]
	}
	return s
}

func sortStatuses(sts []Status) {
	for i := 1; i < len(sts); i++ {
		for j := i; j > 0 && sts[j].Name < sts[j-1].Name; j-- {
			sts[j], sts[j-1] = sts[j-1], sts[j]
		}
	}
}

// ErrSafeMode is returned by restart paths while latched.
var ErrSafeMode = errors.New("watchdog: safe mode is engaged; restarts are suspended")
