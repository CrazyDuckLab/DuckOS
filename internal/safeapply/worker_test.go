package safeapply

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/state"
)

type blockedAdapter struct {
	testAdapter
	started chan struct{}
	release chan struct{}
}

func TestWorkerFailureAndRecoveryEvidence(t *testing.T) {
	for _, restoreFails := range []bool{false, true} {
		t.Run(map[bool]string{false: "restored", true: "recovery-required"}[restoreFails], func(t *testing.T) {
			s := testStore(t)
			a := &capturingAdapter{testAdapter: testAdapter{live: `{"value":0}`, failApply: true, failRestore: restoreFails}}
			c, err := Open(s, a)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			w := NewWorker(c)
			snap, _ := s.Snapshot()
			if _, err = w.Submit(snap.Current.ID, json.RawMessage(`{"value":1}`), "owner", "test", 2*time.Minute); err != nil {
				t.Fatal(err)
			}
			w.Close()
			job, public, err := w.Status()
			if err != nil || job.Error == "" {
				t.Fatal("failure not reported", err)
			}
			if restoreFails {
				if job.Phase != "recovery-required" || public.Pending == nil || len(public.Pending.Recovery) != 0 {
					t.Fatal("recovery state missing or private evidence exposed")
				}
			} else if job.Phase != "failed" || public.Pending != nil {
				t.Fatal("restored failure reported incorrectly")
			}
			encoded, _ := json.Marshal(struct {
				Job   Job
				State any
			}{job, public})
			if strings.Contains(string(encoded), "privateEvidence") {
				t.Fatal("private evidence leaked")
			}
			if _, err = w.Submit(snap.Current.ID, json.RawMessage(`{"value":2}`), "owner", "test", 2*time.Minute); err == nil {
				t.Fatal("closed worker accepted work")
			}
		})
	}
}

func TestWorkerLaterCommitDoesNotRewriteEarlierOutcome(t *testing.T) {
	s := testStore(t)
	c, err := Open(s, &testAdapter{live: `{"value":0}`})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	w := NewWorker(c)
	snap, _ := s.Snapshot()
	candidate := json.RawMessage(`{"value":1}`)
	if _, err = w.Submit(snap.Current.ID, candidate, "owner", "first attempt", 2*time.Minute); err != nil {
		t.Fatal(err)
	}
	w.Close()
	_, pending, err := w.Status()
	if err != nil || pending.Pending == nil {
		t.Fatal("missing pending transaction", err)
	}
	if err = c.Rollback(pending.Pending.ID); err != nil {
		t.Fatal(err)
	}
	later, err := c.Apply(snap.Current.ID, candidate, "owner", "second attempt", 2*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if err = c.Confirm(later.ID); err != nil {
		t.Fatal(err)
	}
	job, _, err := w.Status()
	if err != nil || job.Phase != "rolled-back" {
		t.Fatal("inferred outcome from equal revision digest", job, err)
	}
}

func (a *blockedAdapter) Apply(ctx context.Context, before, next json.RawMessage) error {
	close(a.started)
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-a.release:
		return a.testAdapter.Apply(ctx, before, next)
	}
}
func TestWorkerAdmissionAndStatusWhileApplying(t *testing.T) {
	s := testStore(t)
	a := &blockedAdapter{testAdapter: testAdapter{live: `{"value":0}`}, started: make(chan struct{}), release: make(chan struct{})}
	c, err := Open(s, a)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	w := NewWorker(c)
	defer w.Close()
	defer func() {
		select {
		case <-a.release:
		default:
			close(a.release)
		}
	}()
	snap, _ := s.Snapshot()
	request, err := w.Submit(snap.Current.ID, json.RawMessage(`{"value":1}`), "owner", "test", 2*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-a.started:
	case <-time.After(time.Second):
		t.Fatal("worker did not start")
	}
	job, pending, err := w.Status()
	if err != nil || job.RequestID != request.RequestID || job.Phase != "applying" || pending.Pending == nil {
		t.Fatal("status unavailable during apply")
	}
	if _, err = w.Submit(snap.Current.ID, json.RawMessage(`{"value":2}`), "owner", "test", 2*time.Minute); err == nil {
		t.Fatal("concurrent apply admitted")
	}
	close(a.release)
	w.Close()
	job, pending, err = w.Status()
	if err != nil || job.Phase != "awaiting-confirmation" {
		t.Fatal("worker outcome missing")
	}
	if err = c.Confirm(pending.Pending.ID); err != nil {
		t.Fatal(err)
	}
	job, _, err = w.Status()
	if err != nil || job.Phase != "committed" {
		t.Fatal("confirmed transaction still pending")
	}
}

// refusingAdapter refuses preflight until its gate closes — the
// pre-effects refusal the tombstone machinery records.
type refusingAdapter struct {
	testAdapter
	refuse chan struct{}
}

func (a *refusingAdapter) Preflight(context.Context, json.RawMessage, json.RawMessage) error {
	select {
	case <-a.refuse:
		return errors.Join(ErrBeforeEffects, errors.New("synthetic preflight refusal"))
	default:
		return nil
	}
}

// waitForWorkerIdle waits until the worker's active job finishes.
func waitForWorkerIdle(t *testing.T, w *Worker) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		w.mu.Lock()
		active := w.active
		w.mu.Unlock()
		if !active {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("worker never went idle")
}

// TestWorkerUnwrittenTombstoneBlocksAdmission pins the §2 edge
// (reaccept-095d156): a pre-effects refusal whose durable tombstone
// could not be written must block the admission of any new request
// until the record lands or the process restarts. Otherwise a later
// admission could supersede the deferred refusal (base moves past its
// expected revision) and the earlier outcome would never reach the
// journal. With the journal dark the store poisons itself (the durable
// latch), so the honest recovery is: admission stays closed, restart
// on the healed journal reopens admission, and the engine resolves the
// recordless pending through the operator cancel-admission path.
func TestWorkerUnwrittenTombstoneBlocksAdmission(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	validator := func(b json.RawMessage) error {
		if !json.Valid(b) {
			return errors.New("invalid JSON")
		}
		return nil
	}
	s, err := state.Open(dir, json.RawMessage(`{"value":0}`), validator)
	if err != nil {
		t.Fatal(err)
	}
	a := &refusingAdapter{testAdapter: testAdapter{live: `{"value":0}`}, refuse: make(chan struct{})}
	close(a.refuse)
	c, err := Open(s, a)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	w := NewWorker(c)
	snap, _ := s.Snapshot()
	base := snap.Current.ID
	// Break the journal before the tombstone is written.
	if err := os.Chmod(dir, 0500); err != nil {
		t.Fatal(err)
	}
	rid := "11111111111111111111111111111111"
	if _, err := w.SubmitRequest(base, rid, json.RawMessage(`{"value":1}`), "owner", "deferred refusal", 2*time.Minute); err != nil {
		t.Fatal(err)
	}
	waitForWorkerIdle(t, w)
	// The refusal completed but its tombstone could not land; the
	// worker holds it deferred and REFUSES admission.
	if _, err := w.SubmitRequest(base, "22222222222222222222222222222222", json.RawMessage(`{"value":2}`), "owner", "competing while deferred", 2*time.Minute); !errors.Is(err, state.ErrPending) {
		t.Fatalf("admission must be refused with the pending condition while a tombstone is unwritten, got %v", err)
	}
	// The gate persists across a status poll while the journal is dark.
	_, _, _ = w.Status()
	if _, err := w.SubmitRequest(base, "33333333333333333333333333333333", json.RawMessage(`{"value":3}`), "owner", "still deferred", 2*time.Minute); !errors.Is(err, state.ErrPending) {
		t.Fatalf("the admission gate must persist across polls, got %v", err)
	}
	// Restart on the healed journal: the in-memory refusal was lost
	// with the process; admission reopens. The engine side resolves
	// the recordless pending through the operator path.
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	w.Close()
	_ = s.Close()
	s2, err := state.Open(dir, json.RawMessage(`{"value":0}`), validator)
	if err != nil {
		t.Fatalf("reopen on healed journal: %v", err)
	}
	defer s2.Close()
	c2, err := Open(s2, &refusingAdapter{testAdapter: testAdapter{live: `{"value":0}`}, refuse: make(chan struct{})})
	if err != nil {
		t.Fatal(err)
	}
	defer c2.Close()
	w2 := NewWorker(c2)
	snap2, err := s2.Snapshot()
	if err != nil {
		t.Fatalf("healed snapshot: %v", err)
	}
	if _, err := w2.SubmitRequest(snap2.Current.ID, "44444444444444444444444444444444", json.RawMessage(`{"value":4}`), "owner", "after restart", 2*time.Minute); err != nil {
		t.Fatalf("admission after restart on the healed journal: %v", err)
	}
	waitForWorkerIdle(t, w2)
}
