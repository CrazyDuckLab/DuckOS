//go:build linux

package qos

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"sync"
	"syscall"
	"time"
)

type TCObserver interface {
	Executor
	Observe(context.Context, string) (json.RawMessage, error)
}

// Observe retains configuration, not counters/refcounts that change while
// traffic flows. All qdiscs/classes/filters are included in the ownership proof.
func (e *ExecRunner) Observe(ctx context.Context, link string) (json.RawMessage, error) {
	if !linkPattern.MatchString(link) {
		return nil, errors.New("qos: invalid observation link")
	}
	state := map[string][]map[string]any{}
	for _, kind := range []string{"qdisc", "class", "filter"} {
		cmd := exec.CommandContext(ctx, e.Binary, "-j", kind, "show", "dev", link)
		var out bytes.Buffer
		cmd.Stdout = &out
		if err := cmd.Run(); err != nil {
			return nil, fmt.Errorf("qos: %s observation failed", kind)
		}
		if out.Len() > 1<<20 {
			return nil, errors.New("qos: observation exceeds limit")
		}
		var rows []map[string]any
		if err := json.Unmarshal(out.Bytes(), &rows); err != nil {
			return nil, errors.New("qos: invalid tc observation")
		}
		for _, row := range rows {
			delete(row, "refcnt")
			delete(row, "stats")
			delete(row, "stats2")
		}
		state[kind] = rows
	}
	return json.Marshal(state)
}

type ownedPending struct {
	Before   map[string]json.RawMessage `json:"before"`
	Observed map[string]json.RawMessage `json:"observed"`
	Touched  map[string]bool            `json:"touched"`
	Target   Plan                       `json:"target"`
	InFlight bool                       `json:"inFlight"`
	// AwaitingConfirm marks an apply whose effects are live and
	// verified but whose durable commit waits for the operator's
	// explicit confirmation inside the window (F2: the Safe Apply
	// commit-confirmed contract; the apply never auto-confirms).
	AwaitingConfirm bool       `json:"awaitingConfirm,omitempty"`
	ConfirmDeadline time.Time  `json:"confirmDeadline,omitempty"`
	Actor           string     `json:"actor,omitempty"`
	Reason          string     `json:"reason,omitempty"`
	Expired         *time.Time `json:"expired,omitempty"`
}
type ownedJournal struct {
	Version          int                        `json:"version"`
	Current          Plan                       `json:"current"`
	Previous         Plan                       `json:"previous"`
	Live             map[string]json.RawMessage `json:"live"`
	Pending          *ownedPending              `json:"pending,omitempty"`
	RecoveryRequired bool                       `json:"recoveryRequired"`
}

// OwnedRunner refuses to replace an external qdisc. Every runtime operation
// has a durable before-image and an ownership witness. An interrupted command
// is deliberately recovery_required: restart must not guess who owns a qdisc.
type OwnedRunner struct {
	mu           sync.Mutex
	path         string
	lock         *os.File
	exec         TCObserver
	journal      ownedJournal
	expiryCancel context.CancelFunc
}

func OpenOwnedRunner(dir string, executor TCObserver) (*OwnedRunner, error) {
	if dir == "" {
		return nil, errors.New("qos: journal directory required")
	}
	if executor == nil {
		executor = NewExecRunner("/sbin/tc")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	lock, err := os.OpenFile(filepath.Join(dir, "writer.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		lock.Close()
		return nil, err
	}
	r := &OwnedRunner{path: filepath.Join(dir, "transaction.json"), lock: lock, exec: executor, journal: ownedJournal{Version: 1, Current: Plan{SchemaVersion: SchemaVersion}, Previous: Plan{SchemaVersion: SchemaVersion}, Live: map[string]json.RawMessage{}}}
	armAfterLoad := func() {
		if r.journal.Pending != nil && r.journal.Pending.AwaitingConfirm {
			r.armExpiry(r.journal.Pending.ConfirmDeadline)
		}
	}
	ok := false
	defer func() {
		if !ok {
			r.Close()
		}
	}()
	f, err := os.Open(r.path)
	if err == nil {
		raw, readErr := io.ReadAll(io.LimitReader(f, (4<<20)+1))
		f.Close()
		if readErr != nil || len(raw) > 4<<20 || json.Unmarshal(raw, &r.journal) != nil || r.journal.Version != 1 || r.journal.Current.Valid() != nil || r.journal.Previous.Valid() != nil {
			return nil, errors.New("qos: corrupt durable journal")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if r.journal.Pending != nil {
		// Startup disposition of an unfinished transaction, driven by
		// live evidence from the journal:
		//   - awaiting-confirm, NOT in flight, and the kernel still
		//     matches the verified observed state → the plan stays
		//     confirmable and its expiry timer resumes (restart keeps
		//     the operator's confirm window alive);
		//   - in-flight, live mismatch, or an observation error →
		//     honest recovery-required (the guarded undo replays on the
		//     next recovery path).
		if p := r.journal.Pending; p.AwaitingConfirm && !p.InFlight {
			liveMatches := true
			for link, want := range p.Observed {
				got, err := executor.Observe(ctx, link)
				if err != nil || !bytes.Equal(got, want) {
					liveMatches = false
					break
				}
			}
			if liveMatches {
				armAfterLoad()
			} else {
				r.journal.RecoveryRequired = true
			}
		} else {
			for link := range r.journal.Pending.Before {
				if _, err := executor.Observe(ctx, link); err != nil {
					r.journal.RecoveryRequired = true
				}
			}
			r.journal.RecoveryRequired = true
		}
	} else {
		for link, want := range r.journal.Live {
			got, err := executor.Observe(ctx, link)
			if err != nil || !bytes.Equal(got, want) {
				r.journal.RecoveryRequired = true
			}
		}
		// The reconciled-empty end state: Current carries no plan and
		// every journal-owned link reads back the kernel-default
		// baseline — the operator's rollback DID land (the cake root
		// was withdrawn, the kernel re-installed its mq defaults), and
		// the mismatch that latched recovery-required was the default
		// vs the pre-rollback image. Clear the latch: an empty plan
		// over a baseline surface is exactly the converged state (live
		// witness: the P067 rollback leg latched on the mq/cake swap
		// and the flag never recovered without a journal delete).
		if r.journal.RecoveryRequired && len(r.journal.Current.Steps) == 0 {
			allBaseline := true
			for link := range r.journal.Live {
				got, err := executor.Observe(ctx, link)
				if err != nil || !baseline(got) {
					allBaseline = false
					break
				}
			}
			if allBaseline {
				r.journal.RecoveryRequired = false
				r.journal.Live = map[string]json.RawMessage{}
			}
		}
	}
	if err := r.save(); err != nil {
		return nil, err
	}
	ok = true
	return r, nil
}

func (r *OwnedRunner) Close() error {
	if r.expiryCancel != nil {
		r.expiryCancel()
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.lock == nil {
		return nil
	}
	err := r.lock.Close()
	r.lock = nil
	return err
}

// PendingView returns the durable pending plan, if any: the agreed
// snapshot the Controller adopts on construction so a reopened pending
// stays rollback/confirmable without a separate in-memory pointer.
func (r *OwnedRunner) PendingView() (Plan, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p := r.journal.Pending
	if p == nil || !p.AwaitingConfirm || p.InFlight || r.journal.RecoveryRequired {
		return Plan{}, false
	}
	return p.Target, true
}

func (r *OwnedRunner) Plans() (Plan, Plan) {
	r.mu.Lock()
	defer r.mu.Unlock()
	raw, _ := json.Marshal(r.journal)
	var copy ownedJournal
	_ = json.Unmarshal(raw, &copy)
	return copy.Current, copy.Previous
}
func (r *OwnedRunner) save() error {
	raw, err := json.Marshal(r.journal)
	if err != nil || len(raw) > 4<<20 {
		return errors.New("qos: journal exceeds limit")
	}
	f, err := os.CreateTemp(filepath.Dir(r.path), ".qos-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if _, err = f.Write(raw); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	if err = os.Rename(f.Name(), r.path); err != nil {
		return err
	}
	d, err := os.Open(filepath.Dir(r.path))
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
func (r *OwnedRunner) recovery() error {
	r.journal.RecoveryRequired = true
	_ = r.save()
	return ErrRecoveryRequired
}

func baseline(raw json.RawMessage) bool {
	var state map[string][]map[string]any
	if json.Unmarshal(raw, &state) != nil || len(state["filter"]) != 0 {
		return false
	}
	// The mq device's own per-queue classes are kernel defaults too
	// ("class":"mq", one per queue); any other class kind is operator
	// state.
	for _, c := range state["class"] {
		if c["class"] != "mq" {
			return false
		}
	}
	for _, q := range state["qdisc"] {
		if q["handle"] != "0:" {
			return false
		}
		// The kernel installs its own defaults on a device (noqueue on
		// a veth-style link; mq with per-queue fq_codel leaves on a
		// multiqueue NIC). Those carry no operator intent — the apply
		// replaces them wholesale (del root removes mq and its
		// children). Anything with a NON-zero handle is operator state
		// and stays refused. Live witness: the P067 generator's first
		// live apply on eth2 answered "external tc state is not owned
		// by DuckOS" against the kernel's own mq/fq_codel defaults,
		// which the kernel re-installs faster than any lab teardown.
		switch q["kind"] {
		case "noqueue", "mq", "fq_codel", "pfifo_fast", "fq", "cream":
		default:
			return false
		}
	}
	return true
}
func roots(plan Plan) map[string]Step {
	out := map[string]Step{}
	for _, s := range plan.Steps {
		if s.Kind == StepQdisc && s.Parent == "root" {
			out[s.Link] = s
		}
	}
	return out
}

func (r *OwnedRunner) Apply(ctx context.Context, p Plan) (ApplyOutcome, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.apply(ctx, p)
}
func (r *OwnedRunner) apply(ctx context.Context, p Plan) (out ApplyOutcome, err error) {
	out.StartedAt = time.Now().UTC()
	defer func() {
		out.EndedAt = time.Now().UTC()
		if err != nil {
			out.Error = err.Error()
		}
	}()
	if r.lock == nil || r.journal.RecoveryRequired {
		return out, ErrRecoveryRequired
	}
	r.expireIfDue(time.Now().UTC())
	if r.journal.Pending != nil {
		return out, ErrPendingConfirmation
	}
	if err = p.Valid(); err != nil {
		return out, err
	}
	wanted := roots(p)
	owned := roots(r.journal.Current)
	for _, s := range p.Steps {
		if _, ok := wanted[s.Link]; !ok {
			return out, errors.New("qos: each changed link requires an owned root")
		}
	}
	links := map[string]bool{}
	for link := range wanted {
		links[link] = true
	}
	for link := range owned {
		links[link] = true
	}
	if len(links) > 128 {
		return out, errors.New("qos: too many links")
	}
	before := map[string]json.RawMessage{}
	observed := map[string]json.RawMessage{}
	for link := range links {
		raw, e := r.exec.Observe(ctx, link)
		if e != nil {
			return out, e
		}
		if prior, ok := r.journal.Live[link]; ok {
			if !bytes.Equal(raw, prior) {
				return out, r.recovery()
			}
		} else if !baseline(raw) {
			return out, errors.New("qos: external tc state is not owned by DuckOS")
		}
		before[link] = raw
		observed[link] = raw
	}
	r.journal.Pending = &ownedPending{Before: before, Observed: observed, Touched: map[string]bool{}, Target: p}
	if err = r.save(); err != nil {
		return out, r.recovery()
	}
	// Del root on EVERY touched link: owned links get their previous
	// product state withdrawn; newly-adopted links get the kernel's
	// default root removed so the plan's root can install. The del
	// carries the EXPLICIT root handle (the launcher validates only
	// handle-addressed root mutations; the adopted link's handle is
	// the observed kernel-default root — live witness: eth2's mq at
	// "0:").
	for link := range links {
		handle := "0:"
		rootKind := ""
		if owned, ok := owned[link]; ok {
			handle = owned.Handle
		} else if raw, ok := observed[link]; ok {
			// observed[link] is the STATE MAP (qdisc/class/filter),
			// not a flat rows array.
			var state map[string][]struct {
				Handle string `json:"handle"`
				Parent string `json:"parent"`
				Kind   string `json:"kind"`
			}
			if json.Unmarshal(raw, &state) == nil {
				for _, row := range state["qdisc"] {
					if row.Parent == "" && row.Handle != "" {
						handle = row.Handle
						rootKind = row.Kind
						break
					}
				}
			}
		}
		// A noqueue root is the empty state and an mq root is
		// kernel-managed (tc refuses its deletion outright — "Cannot
		// delete qdisc with handle of zero"): nothing to withdraw —
		// the plan's root step REPLACES it (live witness).
		if _, isOwned := owned[link]; !isOwned && (rootKind == "noqueue" || rootKind == "mq") {
			continue
		}
		argv := []string{"tc", "qdisc", "del", "dev", link, "root", "handle", handle}
		if handle == "0:" {
			// tc refuses a handle-0: deletion; the kernel-default root
			// withdraws with the plain form (the launcher's guard
			// admits it only for the kernel-default kinds).
			argv = []string{"tc", "qdisc", "del", "dev", link, "root"}
		}
		if err = r.operation(ctx, link, argv); err != nil {
			return out, err
		}
	}
	for i, s := range p.Steps {
		argv := (&LinuxRunner{}).argvFor(s)
		// An adopted link's kernel-default root (mq/fq_codel) cannot be
		// deleted — the root step REPLACES it atomically.
		if _, isOwned := owned[s.Link]; !isOwned && len(argv) > 1 && argv[1] == "add" && s.Parent == "root" {
			argv[1] = "replace"
		}
		if err = r.operation(ctx, s.Link, argv); err != nil {
			out.Failed = len(p.Steps) - i
			return out, err
		}
		out.Applied++
	}
	// Runtime identity must match the requested roots, not merely exit zero.
	for link, root := range wanted {
		var rows map[string][]map[string]any
		_ = json.Unmarshal(r.journal.Pending.Observed[link], &rows)
		matched := false
		for _, row := range rows["qdisc"] {
			if len(root.Args) > 0 && row["kind"] == root.Args[0] && row["handle"] == root.Handle {
				matched = true
			}
		}
		if !matched {
			return out, r.recovery()
		}
	}
	// F2: the effects are live and verified; the durable commit waits
	// for the operator's explicit confirmation inside the window. The
	// window is INDEPENDENT of the caller's HTTP deadline: a 6-second
	// request timeout must not shrink a five-minute confirmation window
	// (audit: TestAuditQoSConfirmWindowOutlivesRequest). The HTTP
	// handler may report the awaiting state and return; the expiry
	// goroutine owns the deadline from here.
	deadline := time.Now().UTC().Add(confirmWindow)
	r.journal.Pending.AwaitingConfirm = true
	r.journal.Pending.ConfirmDeadline = deadline
	if err = r.save(); err != nil {
		return out, r.recovery()
	}
	r.armExpiry(deadline)
	out.AwaitingConfirm = true
	out.ConfirmDeadline = deadline
	return out, nil
}

// armExpiry starts (or restarts) the bounded background timer that
// enforces the confirmation window without client traffic: when the
// deadline passes, the touched links are rolled back to their durable
// before-images through the guarded undo and the pending record clears
// (audit: TestAuditQoSUndoRunsWhenClientLeaves). The timer takes the
// same mutex as Confirm, so exactly one of them makes the final
// decision; the loser observes Pending == nil and stops.
func (r *OwnedRunner) armExpiry(deadline time.Time) {
	if r.expiryCancel != nil {
		r.expiryCancel()
	}
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	r.expiryCancel = cancel
	go func() {
		<-ctx.Done()
		if ctx.Err() == context.Canceled {
			return // superseded by a newer apply or satisfied by Confirm
		}
		r.mu.Lock()
		defer r.mu.Unlock()
		r.expireIfDue(time.Now().UTC())
	}()
}

// ConfirmDeadlineOrZero exports the effective confirm window for
// callers building honest status documents.
var confirmWindow = 5 * time.Minute

// SetConfirmWindow adjusts the confirmation window (tests; production
// keeps the 5-minute default).
func SetConfirmWindow(d time.Duration) {
	if d > 0 {
		confirmWindow = d
	}
}

// Confirm commits the awaiting plan durably: the live kernel state is
// re-verified against the pending ownership proof, then the plan is
// promoted (Previous=Current, Current=Target) and the pending record
// clears. A mismatched live state is a recovery-required refusal, never
// a blind commit.
func (r *OwnedRunner) Confirm(ctx context.Context) (ApplyOutcome, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := ApplyOutcome{StartedAt: time.Now().UTC()}
	defer func() { out.EndedAt = time.Now().UTC() }()
	if r.lock == nil || r.journal.RecoveryRequired {
		return out, ErrRecoveryRequired
	}
	p := r.journal.Pending
	if p == nil || !p.AwaitingConfirm {
		return out, errors.New("qos: no plan is awaiting confirmation")
	}
	r.expireIfDue(time.Now().UTC())
	if r.journal.Pending == nil || !r.journal.Pending.AwaitingConfirm {
		return out, errors.New("qos: the confirmation window expired; the plan rolled back")
	}
	for link, want := range p.Observed {
		actual, err := r.exec.Observe(ctx, link)
		if err != nil || !bytes.Equal(actual, want) {
			return out, r.recovery()
		}
	}
	pending := r.journal.Pending
	r.journal.Previous = r.journal.Current
	r.journal.Current = pending.Target
	r.journal.Live = map[string]json.RawMessage{}
	for link, raw := range pending.Observed {
		if pending.Touched[link] {
			r.journal.Live[link] = raw
		} else if existing, ok := r.journal.Live[link]; ok {
			r.journal.Live[link] = existing
		}
	}
	r.journal.Pending = nil
	if err := r.save(); err != nil {
		return out, r.recovery()
	}
	out.Applied = len(pending.Touched)
	return out, nil
}

// expireIfDue rolls back an expired awaiting-confirm plan: the touched
// links return to their durable before-images through the guarded undo,
// and the pending record clears. The rollback outcome is recorded in
// the pending Expired field before the undo so a crash mid-undo still
// reads as "expired, undoing" on restart.
func (r *OwnedRunner) expireIfDue(now time.Time) {
	p := r.journal.Pending
	if p == nil || !p.AwaitingConfirm || p.InFlight {
		return
	}
	if now.Before(p.ConfirmDeadline) {
		return
	}
	expired := now
	p.Expired = &expired
	if err := r.save(); err != nil {
		r.recovery()
		return
	}
	if _, err := r.undo(context.Background()); err != nil {
		// undo() already latched recovery-required on any uncertain
		// step; nothing else to record here.
		return
	}
}

func (r *OwnedRunner) operation(ctx context.Context, link string, args []string) error {
	p := r.journal.Pending
	actual, err := r.exec.Observe(ctx, link)
	if err != nil || !bytes.Equal(actual, p.Observed[link]) {
		return r.recovery()
	}
	p.InFlight = true
	if err = r.save(); err != nil {
		return r.recovery()
	}
	err = r.exec.Run(ctx, args)
	observeCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	after, observeErr := r.exec.Observe(observeCtx, link)
	if observeErr != nil {
		return r.recovery()
	}
	if err != nil {
		// A failed/cancelled command with changed state has uncertain effects.
		if !bytes.Equal(after, actual) {
			return r.recovery()
		}
		p.InFlight = false
		if saveErr := r.save(); saveErr != nil {
			return r.recovery()
		}
		return err
	}
	p.Observed[link] = after
	p.Touched[link] = true
	p.InFlight = false
	if err = r.save(); err != nil {
		return r.recovery()
	}
	return nil
}

func (r *OwnedRunner) Rollback(ctx context.Context, current, previous Plan) (ApplyOutcome, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.journal.RecoveryRequired || r.lock == nil {
		return ApplyOutcome{Error: ErrRecoveryRequired.Error()}, ErrRecoveryRequired
	}
	if r.journal.Pending == nil {
		// Failed admission has no effects to undo. An explicit rollback is
		// admitted only against the actual committed plan, never a failed plan.
		a, _ := json.Marshal(current)
		b, _ := json.Marshal(r.journal.Current)
		if !bytes.Equal(a, b) {
			return ApplyOutcome{}, nil
		}
		out, err := r.apply(ctx, r.journal.Previous)
		if err != nil && r.journal.Pending != nil {
			_, _ = r.undo(context.WithoutCancel(ctx))
		}
		return out, err
	}
	return r.undo(ctx)
}
func (r *OwnedRunner) undo(ctx context.Context) (out ApplyOutcome, err error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 16*time.Second)
	defer cancel()
	p := r.journal.Pending
	if p.InFlight {
		return out, r.recovery()
	}
	links := []string{}
	for link := range p.Touched {
		links = append(links, link)
	}
	sort.Strings(links)
	for _, link := range links {
		actual, e := r.exec.Observe(ctx, link)
		if e != nil || !bytes.Equal(actual, p.Observed[link]) {
			return out, r.recovery()
		}
		if !baseline(actual) {
			// The del names the OBSERVED root handle: an owned root
			// (cake at "1:") is admitted only by the explicit-handle
			// form — the plain form is the kernel-default admission.
			// actual is the STATE MAP (qdisc/class/filter keys), NOT a
			// flat rows array: unmarshalling it as a slice fails
			// silently and the handle never lands, so the launcher
			// refuses the owned root and the undo latches
			// recovery-required (live witness: the independent
			// first-pending-rollback probe on the real launcher,
			// outputs/codex-handoff-22a35fe/qos-pending.log).
			argv := []string{"tc", "qdisc", "del", "dev", link, "root"}
			var state map[string][]struct {
				Handle string `json:"handle"`
				Parent string `json:"parent"`
			}
			if json.Unmarshal(actual, &state) == nil {
				for _, row := range state["qdisc"] {
					if row.Parent == "" && row.Handle != "" && row.Handle != "0:" {
						argv = append(argv, "handle", row.Handle)
						break
					}
				}
			}
			if e = r.operation(ctx, link, argv); e != nil {
				return out, r.recovery()
			}
		}
	}
	for _, s := range r.journal.Current.Steps {
		if p.Touched[s.Link] {
			if e := r.operation(ctx, s.Link, (&LinuxRunner{}).argvFor(s)); e != nil {
				return out, r.recovery()
			}
			out.Applied++
		}
	}
	for link, want := range p.Before {
		actual, e := r.exec.Observe(ctx, link)
		if e != nil || !bytes.Equal(actual, want) {
			return out, r.recovery()
		}
	}
	r.journal.Pending = nil
	if err = r.save(); err != nil {
		return out, r.recovery()
	}
	return out, nil
}
func (r *OwnedRunner) State(ctx context.Context) (RunnerState, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.expireIfDue(time.Now().UTC())
	// RecoveryRequired has PRIORITY over the awaiting view: a pending
	// whose live evidence no longer matches (or that was flagged during
	// journal load) is NOT confirmable, and publishing it as awaiting
	// would hide the recovery state from the operator
	// (audit: TestAuditReopenMismatchReportsRecovery).
	if r.journal.RecoveryRequired {
		return RunnerState{Error: ErrRecoveryRequired.Error()}, ErrRecoveryRequired
	}
	if p := r.journal.Pending; p != nil && p.AwaitingConfirm && !p.InFlight {
		return RunnerState{
			AwaitingConfirm: true,
			ConfirmDeadline: p.ConfirmDeadline,
			Steps:           len(p.Target.Steps),
			// Error stays empty: this is a pending state, not a failure.
		}, nil
	}
	for link, want := range r.journal.Live {
		got, err := r.exec.Observe(ctx, link)
		if err != nil || !bytes.Equal(got, want) {
			return RunnerState{Error: ErrRecoveryRequired.Error()}, r.recovery()
		}
	}
	return RunnerState{HasShapers: len(r.journal.Live)}, nil
}
