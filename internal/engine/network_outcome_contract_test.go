package engine

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/agent"
	"github.com/CrazyDuckLab/DuckOS/internal/identity"
	"github.com/CrazyDuckLab/DuckOS/internal/network"
	"github.com/CrazyDuckLab/DuckOS/internal/safeapply"
	"github.com/CrazyDuckLab/DuckOS/internal/state"
)

// The terminal-outcome contract for a network Safe Apply refusal
// (P1, independent acceptance 9879dae): an Agent-side refusal that
// provably happened before any host effect is recorded durably in the
// Agent journal, bound to the transaction identity. The Engine adopts
// the receipt after verifying it matches its own pending, and frees
// the queue durably. No background authority mints outcomes and no
// operator bearer reaches durable state. These tests run the real
// stores, the real Agent handler, the real Safe Apply worker and the
// Engine over local Unix IPC; only the Linux adapter is synthetic.

const tocToken = "toc-forwarded-operator-token-0123456789abcdef"

// tocAccess grants ConfigureNetwork to the fixture's forwarded token
// only — the agent-boundary re-authorization contract.
type tocAccess struct{}

func (tocAccess) Authorize(token string, p identity.Permission) (identity.User, error) {
	if token == tocToken && p == identity.ConfigureNetwork {
		return identity.User{Username: "owner", Role: identity.Owner}, nil
	}
	return identity.User{}, errors.New("forbidden")
}

func tocCtx() context.Context {
	return WithForwardedToken(WithAuthenticatedActor(context.Background(), "owner"), tocToken)
}

func tocID(t *testing.T) string {
	t.Helper()
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(b[:])
}

// tocAdapter is the synthetic network adapter with fault knobs and
// effect counters. Refusals return a distinctive reason so tests can
// check the refusal cause separately from the terminal enum.
type tocAdapter struct {
	journalTestAdapter
	preflightErr  error
	refuse        atomic.Bool // when set, Preflight returns preflightErr
	preflightGate chan struct{}
	preflights    atomic.Int32
	applies       atomic.Int32
	lastApply     atomic.Value // string: last applied candidate bytes
}

func (a *tocAdapter) Preflight(context.Context, json.RawMessage, json.RawMessage) error {
	a.preflights.Add(1)
	if a.preflightGate != nil {
		<-a.preflightGate
	}
	if a.refuse.Load() {
		return a.preflightErr
	}
	return nil
}

func (a *tocAdapter) Apply(_ context.Context, _, next json.RawMessage) error {
	a.applies.Add(1)
	a.lastApply.Store(string(next))
	a.live = append(json.RawMessage(nil), next...)
	return nil
}

// tocStack owns one full Engine+Agent pair over a local Unix socket.
type tocStack struct {
	t             *testing.T
	dir           string
	canonical     *state.Store
	canonicalDir  string
	execution     *state.Store
	executionDir  string
	adapter       *tocAdapter
	service       *agent.NetworkService
	handler       *agent.Handler
	server        *http.Server
	socket        string
	engine        *Engine
	net           *Networking
	cfg           *Config
	dropApply     atomic.Bool // apply POSTs accepted then dropped, never handled
	loseApplyResp atomic.Bool // apply POSTs handled, response discarded
	submissions   atomic.Int32
}

func tocOpenStore(t *testing.T, dir string) *state.Store {
	t.Helper()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	s, err := state.Open(dir, json.RawMessage(`{"version":1}`), func(raw json.RawMessage) error { _, err := network.Decode(raw); return err })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// startAgent builds a fresh Agent (controller, service, handler) on the
// stack's socket from the existing execution store. Used at startup and
// after an Agent restart.
func (s *tocStack) startAgent() {
	s.t.Helper()
	controller, err := safeapply.Open(s.execution, s.adapter)
	if err != nil {
		s.t.Fatal(err)
	}
	service, err := agent.NewNetworkService(controller)
	if err != nil {
		s.t.Fatal(err)
	}
	if err := service.StartupVerify(context.Background(), &emptyBootKernel{tables: []int{10000}}, network.Enrollment{Version: 1, CreatedAt: time.Now().UTC(), FirewallTable: "inet duckos", PolicyRouting: true, NetworkdReload: true, RoutingTables: []int{10000}, Physical: []network.PhysicalBinding{
		{ID: "uplink", Name: "testwan0", MAC: "02:00:00:00:00:01"},
		{ID: "inside", Name: "testlan0", MAC: "02:00:00:00:00:02"},
	}, VLANNames: []string{"testguest0"}}); err != nil {
		s.t.Fatal(err)
	}
	s.service = service
	s.startListener()
}

// startListener (re)opens the IPC listener. The Engine dials per
// request, so a listener restart is transparent to it.
func (s *tocStack) startListener() {
	s.t.Helper()
	handler := agent.NewHandler(nil)
	handler.EnableNetwork(s.service)
	handler.EnableNetworkAccess(tocAccess{})
	s.handler = handler
	stack := s
	s.server = &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == agent.NetworkPrefix+"apply" {
			stack.submissions.Add(1)
		}
		if stack.dropApply.Load() && r.URL.Path == agent.NetworkPrefix+"apply" {
			// The request is accepted by the transport and then lost:
			// the Agent never sees it, nothing durable can result.
			conn, _, err := w.(http.Hijacker).Hijack()
			if err == nil {
				conn.Close()
			}
			return
		}
		if stack.loseApplyResp.Load() && r.URL.Path == agent.NetworkPrefix+"apply" {
			// The Agent admits and processes the request but the
			// acknowledgement never reaches the Engine.
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, r)
			conn, _, err := w.(http.Hijacker).Hijack()
			if err == nil {
				conn.Close()
			}
			return
		}
		handler.ServeHTTP(w, r)
	})}
	listener, err := net.Listen("unix", s.socket)
	if err != nil {
		s.t.Fatal(err)
	}
	go s.server.Serve(listener)
}

func (s *tocStack) stopListener() {
	s.t.Helper()
	if s.server != nil {
		s.server.Close()
		s.server = nil
	}
}

func (s *tocStack) stopAgent() {
	s.t.Helper()
	s.stopListener()
	if s.service != nil {
		_ = s.service.Close()
		s.service = nil
	}
}

func tocNewStack(t *testing.T, adapter *tocAdapter) *tocStack {
	t.Helper()
	dir, err := os.MkdirTemp("", "duck-toc-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	s := &tocStack{t: t, dir: dir, adapter: adapter, socket: filepath.Join(dir, "a.sock")}
	s.canonicalDir = filepath.Join(dir, "canonical")
	s.executionDir = filepath.Join(dir, "execution")
	for _, d := range []string{s.canonicalDir, s.executionDir} {
		if err := os.Mkdir(d, 0700); err != nil {
			t.Fatal(err)
		}
	}
	s.canonical = tocOpenStore(t, s.canonicalDir)
	s.execution = tocOpenStore(t, s.executionDir)
	s.startAgent()
	e := New(s.socket, "test")
	s.engine = e
	n, err := e.EnableNetworking(s.canonical)
	if err != nil {
		t.Fatal(err)
	}
	s.net = n
	cfg, err := e.EnableConfig(s.canonical)
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.EnableNetworking(n); err != nil {
		t.Fatal(err)
	}
	s.cfg = cfg
	t.Cleanup(func() { s.stopAgent(); n.Close() })
	return s
}

func tocCandidateRevision(t *testing.T, octet int) string {
	t.Helper()
	return mustDigest(t, tocCandidate(t, octet))
}

func tocCandidate(t *testing.T, octet int) json.RawMessage {
	t.Helper()
	return json.RawMessage(fmt.Sprintf(`{"version":1,"interfaces":[{"id":"inside","name":"testlan0","kind":"physical","role":"lan","mtu":1500,"dhcpClient":"none","management":true,"addresses":["198.51.100.%d/24"]}]}`, octet))
}

func tocWait(t *testing.T, timeout time.Duration, what string, ready func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if ready() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// tocNoGrace removes the admission-absence grace so operator rollback
// tests do not sleep for the production 65s window.
func tocNoGrace(t *testing.T) {
	t.Helper()
	old := admissionAbsenceGrace
	admissionAbsenceGrace = 0
	t.Cleanup(func() { admissionAbsenceGrace = old })
}

// tocJournalsFreeOfBearer proves the operator bearer never reached
// durable state on either side.
func tocJournalsFreeOfBearer(t *testing.T, dirs ...string) {
	t.Helper()
	for _, dir := range dirs {
		raw, err := os.ReadFile(filepath.Join(dir, "state.json"))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), tocToken) || strings.Contains(string(raw), "Bearer") {
			t.Fatalf("durable journal at %s carries operator credential material", dir)
		}
	}
}

func tocJournalHasReceipt(t *testing.T, store *state.Store, txID, base, candidate, result string) bool {
	t.Helper()
	snap, err := store.Snapshot()
	if err != nil {
		return false
	}
	for _, o := range snap.Outcomes {
		if o.TransactionID == txID && o.Result == result && o.Before == base && o.Candidate == candidate {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------------------
// 1. Preflight refusal before effects: durable refusal in the Agent
// journal bound to the transaction, engine adoption, zero effects, and a
// successful fresh apply afterwards.
func TestTerminalOutcomePreflightRefusalThenFreshApply(t *testing.T) {
	adapter := &tocAdapter{preflightErr: errors.New("synthetic preflight refusal before effects")}
	adapter.refuse.Store(true)
	s := tocNewStack(t, adapter)
	snap, err := s.canonical.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	base := snap.Current.ID
	rid := tocID(t)
	tx, err := s.net.Apply(tocCtx(), tocCandidate(t, 10), base, "owner", "refusal then fresh apply", 120, rid)
	if err != nil {
		t.Fatal(err)
	}
	if tx.ID != rid {
		t.Fatalf("engine must admit the caller identity, got %s want %s", tx.ID, rid)
	}
	// The Agent journal durably answers for the identity; read
	// independently of the Engine.
	tocWait(t, 5*time.Second, "durable refusal in agent journal", func() bool {
		return tocJournalHasReceipt(t, s.execution, tx.ID, base, tx.Candidate.ID, "rolled-back")
	})
	if adapter.applies.Load() != 0 {
		t.Fatalf("a preflight refusal must run zero effects, got %d", adapter.applies.Load())
	}
	if adapter.preflights.Load() != 1 {
		t.Fatalf("the refusal cause must be exactly one preflight call, got %d", adapter.preflights.Load())
	}
	// The Engine accepts the receipt after verifying it matches its own
	// pending, and frees the queue durably.
	var final NetworkState
	tocWait(t, 5*time.Second, "engine adoption of the refusal", func() bool {
		st, err := s.net.Status(context.Background())
		if err != nil {
			return false
		}
		final = st
		return st.Pending == nil
	})
	if final.Current.ID != base || len(final.Outcomes) != 1 || final.Outcomes[0].TransactionID != tx.ID || final.Outcomes[0].Result != "rolled-back" {
		t.Fatalf("engine terminal state diverged: %+v", final)
	}
	// The public status surface (GET /api/v1/config/status backing)
	// shows the changed status.
	pub, err := s.cfg.Status(tocCtx())
	if err != nil {
		t.Fatal(err)
	}
	if pub.Pending != nil || len(pub.Outcomes) != 1 || pub.Outcomes[0].Result != "rolled-back" || pub.Outcomes[0].TransactionID != tx.ID {
		t.Fatalf("public status did not publish the terminal outcome: %+v", pub)
	}
	// A fresh apply with a new identity succeeds end to end.
	adapter.refuse.Store(false)
	rid2 := tocID(t)
	tx2, err := s.net.Apply(tocCtx(), tocCandidate(t, 11), base, "owner", "fresh apply after refusal", 120, rid2)
	if err != nil {
		t.Fatalf("fresh apply after a durable refusal must be admitted: %v", err)
	}
	tocWait(t, 5*time.Second, "fresh apply awaiting confirmation", func() bool {
		st, err := s.net.Status(context.Background())
		return err == nil && st.Pending != nil && st.Pending.ID == tx2.ID && st.Pending.Phase == state.AwaitingConfirmation
	})
	if err := s.net.Confirm(tocCtx(), tx2.ID); err != nil {
		t.Fatal(err)
	}
	tocWait(t, 5*time.Second, "fresh apply committed", func() bool {
		st, err := s.net.Status(context.Background())
		return err == nil && st.Pending == nil && st.Current.ID == tx2.Candidate.ID
	})
	if adapter.applies.Load() != 1 {
		t.Fatalf("effects must run exactly once, got %d", adapter.applies.Load())
	}
	tocJournalsFreeOfBearer(t, s.canonicalDir, s.executionDir)
}

// ---------------------------------------------------------------------------
// 2. Lost apply acknowledgement, then Agent restart, Engine restart and
// joint restart: the terminal outcome stays available under the same
// transaction identity.
func TestTerminalOutcomeSurvivesAgentEngineRestarts(t *testing.T) {
	adapter := &tocAdapter{preflightErr: errors.New("synthetic preflight refusal before effects")}
	adapter.refuse.Store(true)
	s := tocNewStack(t, adapter)
	s.loseApplyResp.Store(true)
	snap, err := s.canonical.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	base := snap.Current.ID
	rid := tocID(t)
	tx, err := s.net.Apply(tocCtx(), tocCandidate(t, 20), base, "owner", "lost ack refusal", 120, rid)
	if err != nil {
		t.Fatal(err)
	}
	// The tombstone lands in the Agent journal while the Engine's
	// acknowledgement was lost.
	tocWait(t, 5*time.Second, "durable refusal after lost ack", func() bool {
		return tocJournalHasReceipt(t, s.execution, tx.ID, base, tx.Candidate.ID, "rolled-back")
	})
	// Take the IPC down before the Engine can reconcile, so adoption
	// can only happen after the restarts below.
	s.stopListener()
	time.Sleep(1500 * time.Millisecond)
	// Agent restart alone: the durable receipt survives.
	s.stopAgent()
	s.startAgent()
	st, err := s.net.Status(context.Background())
	if err != nil {
		t.Fatalf("status after agent restart: %v", err)
	}
	if st.Pending != nil || len(st.Outcomes) != 1 || st.Outcomes[0].TransactionID != tx.ID || st.Outcomes[0].Result != "rolled-back" {
		t.Fatalf("agent restart lost the terminal receipt: %+v", st)
	}
	// Engine restart alone: same identity, no duplicate receipt.
	s.net.Close()
	n2, err := s.engine.EnableNetworking(s.canonical)
	if err != nil {
		t.Fatal(err)
	}
	s.net = n2
	st, err = n2.Status(context.Background())
	if err != nil {
		t.Fatalf("status after engine restart: %v", err)
	}
	if st.Pending != nil || len(st.Outcomes) != 1 || st.Outcomes[0].TransactionID != tx.ID {
		t.Fatalf("engine restart lost or duplicated the terminal receipt: %+v", st)
	}
	// Joint restart: both sides rebuilt from their durable journals.
	s.stopAgent()
	n2.Close()
	s.startAgent()
	n3, err := s.engine.EnableNetworking(s.canonical)
	if err != nil {
		t.Fatal(err)
	}
	s.net = n3
	t.Cleanup(func() { n3.Close() })
	st, err = n3.Status(context.Background())
	if err != nil {
		t.Fatalf("status after joint restart: %v", err)
	}
	if st.Pending != nil || len(st.Outcomes) != 1 || st.Outcomes[0].TransactionID != tx.ID || st.Outcomes[0].Result != "rolled-back" {
		t.Fatalf("joint restart lost the terminal receipt: %+v", st)
	}
	if st.Current.ID != base {
		t.Fatalf("a refusal must not move the current revision: %s", st.Current.ID)
	}
	tocJournalsFreeOfBearer(t, s.canonicalDir, s.executionDir)
}

// ---------------------------------------------------------------------------
// 3. Duplicate apply during an active operation, competing revision, and
// exactly-once effects.
func TestTerminalOutcomeDuplicateAndCompetingApplies(t *testing.T) {
	adapter := &tocAdapter{preflightGate: make(chan struct{})}
	s := tocNewStack(t, adapter)
	snap, err := s.canonical.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	base := snap.Current.ID
	rid := tocID(t)
	cand := tocCandidate(t, 30)
	tx, err := s.net.Apply(tocCtx(), cand, base, "owner", "duplicate window", 120, rid)
	if err != nil {
		t.Fatal(err)
	}
	tocWait(t, 5*time.Second, "engine pending applying", func() bool {
		st, err := s.net.Status(context.Background())
		return err == nil && st.Pending != nil && st.Pending.ID == tx.ID && st.Pending.Phase == state.Applying
	})
	// Same identity resubmitted while active: idempotent, no new
	// submission, effects stay at zero.
	tx2, err := s.net.Apply(tocCtx(), cand, base, "owner", "duplicate window", 120, rid)
	if err != nil {
		t.Fatalf("same-identity retry must dedupe: %v", err)
	}
	if tx2.ID != tx.ID {
		t.Fatalf("idempotent retry diverged: %+v", tx2)
	}
	// Competing revision while active: refused.
	if _, err := s.net.Apply(tocCtx(), tocCandidate(t, 31), base, "owner", "competing", 120, tocID(t)); !errors.Is(err, state.ErrPending) {
		t.Fatalf("competing revision must be refused with ErrPending, got %v", err)
	}
	// Direct Agent duplicate while the worker is busy: refused at the
	// agent boundary as well.
	body, _ := json.Marshal(agent.NetworkApply{RequestID: tocID(t), ExpectedRevision: base, Candidate: tocCandidate(t, 32), Actor: "owner", Reason: "direct duplicate", ConfirmSeconds: 120, CreatedAt: time.Now().UTC()})
	req := httptest.NewRequest(http.MethodPost, agent.NetworkPrefix+"apply", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+tocToken)
	w := httptest.NewRecorder()
	s.handler.ServeHTTP(w, req)
	if w.Code != http.StatusConflict {
		t.Fatalf("direct agent duplicate must 409, got %d: %s", w.Code, w.Body.String())
	}
	if adapter.applies.Load() != 0 {
		t.Fatalf("no effects may run while the preflight gate is closed, got %d", adapter.applies.Load())
	}
	close(adapter.preflightGate)
	tocWait(t, 5*time.Second, "gated apply reaching awaiting-confirmation", func() bool {
		st, err := s.net.Status(context.Background())
		return err == nil && st.Pending != nil && st.Pending.ID == tx.ID && st.Pending.Phase == state.AwaitingConfirmation
	})
	if adapter.applies.Load() != 1 || adapter.preflights.Load() != 1 {
		t.Fatalf("effects must run exactly once: applies=%d preflights=%d", adapter.applies.Load(), adapter.preflights.Load())
	}
	if s.submissions.Load() != 1 {
		t.Fatalf("the agent must receive exactly one apply submission, got %d", s.submissions.Load())
	}
	if err := s.net.Confirm(tocCtx(), tx.ID); err != nil {
		t.Fatal(err)
	}
	tocWait(t, 5*time.Second, "committed", func() bool {
		st, err := s.net.Status(context.Background())
		return err == nil && st.Pending == nil && st.Current.ID == tx.Candidate.ID
	})
	// The competing revision against the moved base loses with the
	// optimistic-concurrency conflict, not silently.
	if _, err := s.net.Apply(tocCtx(), tocCandidate(t, 33), base, "owner", "stale base", 120, tocID(t)); !errors.Is(err, state.ErrConflict) {
		t.Fatalf("stale-base apply must conflict, got %v", err)
	}
}

// ---------------------------------------------------------------------------
// 4. A stale receipt stays bound to its original transaction and can
// never be delivered against a new pending or replayed as an apply.
func TestTerminalOutcomeStaleReceiptBoundToOriginalTransaction(t *testing.T) {
	adapter := &tocAdapter{}
	s := tocNewStack(t, adapter)
	snap, err := s.canonical.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	base := snap.Current.ID
	rid := tocID(t)
	tx1, err := s.net.Apply(tocCtx(), tocCandidate(t, 40), base, "owner", "first transaction", 120, rid)
	if err != nil {
		t.Fatal(err)
	}
	tocWait(t, 5*time.Second, "first awaiting confirmation", func() bool {
		st, err := s.net.Status(context.Background())
		return err == nil && st.Pending != nil && st.Pending.ID == tx1.ID && st.Pending.Phase == state.AwaitingConfirmation
	})
	if err := s.net.Confirm(tocCtx(), tx1.ID); err != nil {
		t.Fatal(err)
	}
	tocWait(t, 5*time.Second, "first committed", func() bool {
		st, err := s.net.Status(context.Background())
		return err == nil && st.Pending == nil && st.Current.ID == tx1.Candidate.ID
	})
	// New pending on the new base.
	rid2 := tocID(t)
	tx2, err := s.net.Apply(tocCtx(), tocCandidate(t, 41), tx1.Candidate.ID, "owner", "second transaction", 120, rid2)
	if err != nil {
		t.Fatal(err)
	}
	tocWait(t, 5*time.Second, "second pending", func() bool {
		st, err := s.net.Status(context.Background())
		return err == nil && st.Pending != nil && st.Pending.ID == tx2.ID
	})
	// Delivering the OLD receipt against the NEW pending is refused.
	err = s.canonical.Reconcile(state.Outcome{TransactionID: tx1.ID, Before: tx2.Before, Candidate: tx2.Candidate.ID, Result: "committed", CompletedAt: time.Now().UTC()})
	if !errors.Is(err, state.ErrConflict) {
		t.Fatalf("stale receipt against new pending must conflict, got %v", err)
	}
	// The old identity cannot be applied again on the Agent either.
	err = s.execution.RejectRequest(tx1.Candidate.ID, tx1.ID, tocCandidate(t, 42), "owner", "replay attempt")
	if !errors.Is(err, state.ErrConflict) {
		t.Fatalf("spent identity must conflict, got %v", err)
	}
	// The second transaction resolves normally with its own receipt.
	if err := s.net.Rollback(tocCtx(), tx2.ID); err != nil {
		t.Fatal(err)
	}
	tocWait(t, 5*time.Second, "second rolled back", func() bool {
		st, err := s.net.Status(context.Background())
		return err == nil && st.Pending == nil && st.Current.ID == tx1.Candidate.ID
	})
	st, err := s.net.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range st.Outcomes {
		if o.TransactionID == tx2.ID && o.Result != "rolled-back" {
			t.Fatalf("second transaction receipt corrupted: %+v", o)
		}
		if o.TransactionID == tx1.ID && o.Result != "committed" {
			t.Fatalf("original receipt mutated: %+v", o)
		}
	}
}

// ---------------------------------------------------------------------------
// 5. IPC unavailable: the pending keeps its last verifiable phase, no
// terminal is invented, and adoption resumes when evidence is reachable.
func TestTerminalOutcomeAgentUnavailablePublishesDurablePhase(t *testing.T) {
	adapter := &tocAdapter{preflightErr: errors.New("synthetic preflight refusal before effects"), preflightGate: make(chan struct{})}
	adapter.refuse.Store(true)
	s := tocNewStack(t, adapter)
	snap, err := s.canonical.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	base := snap.Current.ID
	rid := tocID(t)
	tx, err := s.net.Apply(tocCtx(), tocCandidate(t, 50), base, "owner", "ipc outage", 120, rid)
	if err != nil {
		t.Fatal(err)
	}
	tocWait(t, 5*time.Second, "pending applying", func() bool {
		st, err := s.net.Status(context.Background())
		return err == nil && st.Pending != nil && st.Pending.Phase == state.Applying
	})
	// The Agent must have admitted the job before the listener goes
	// away, otherwise the submission never happened at all.
	tocWait(t, 5*time.Second, "agent job admitted", func() bool {
		st, err := s.net.Status(context.Background())
		return err == nil && st.Agent != nil && st.Agent.Job.RequestID == tx.ID && st.Agent.Job.Phase == "preflight"
	})
	s.stopListener()
	if _, err := s.net.Status(context.Background()); err == nil {
		t.Fatal("status with a dead IPC must not claim success")
	}
	// The engine journal keeps the verifiable phase and no terminal.
	jsnap, err := s.canonical.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if jsnap.Pending == nil || jsnap.Pending.ID != tx.ID || jsnap.Pending.Phase != state.Applying || len(jsnap.Outcomes) != 0 {
		t.Fatalf("IPC outage must not mint a terminal outcome: %+v", jsnap)
	}
	// The public config status (store-only) keeps publishing the phase.
	pub, err := s.cfg.Status(tocCtx())
	if err != nil {
		t.Fatalf("public status must survive an agent outage: %v", err)
	}
	if pub.Pending == nil || pub.Pending.Phase != string(state.Applying) {
		t.Fatalf("public status lost the pending phase: %+v", pub)
	}
	// Evidence becomes reachable again: the refusal completes, the
	// tombstone lands, the engine adopts by identity.
	close(adapter.preflightGate)
	tocWait(t, 5*time.Second, "tombstone during outage", func() bool {
		return tocJournalHasReceipt(t, s.execution, tx.ID, base, tx.Candidate.ID, "rolled-back")
	})
	s.startListener()
	tocWait(t, 5*time.Second, "adoption after IPC recovery", func() bool {
		st, err := s.net.Status(context.Background())
		return err == nil && st.Pending == nil && len(st.Outcomes) == 1 && st.Outcomes[0].TransactionID == tx.ID
	})
}

// ---------------------------------------------------------------------------
// 6. Durable-record write error: the refusal tombstone cannot land while
// the journal is unwritable — the state stays explained (job failed, no
// false terminal, verifiable phase preserved) and the deferred record
// converges on the next status poll once the fault clears.
func TestTerminalOutcomeWriteErrorExplainedThenOperatorRecovery(t *testing.T) {
	adapter := &tocAdapter{preflightErr: errors.New("synthetic preflight refusal before effects"), preflightGate: make(chan struct{})}
	adapter.refuse.Store(true)
	s := tocNewStack(t, adapter)
	snap, err := s.canonical.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	base := snap.Current.ID
	rid := tocID(t)
	tx, err := s.net.Apply(tocCtx(), tocCandidate(t, 60), base, "owner", "write error", 120, rid)
	if err != nil {
		t.Fatal(err)
	}
	// The Agent must have admitted the job before the journal goes dark.
	tocWait(t, 5*time.Second, "agent job admitted", func() bool {
		st, err := s.net.Status(context.Background())
		return err == nil && st.Agent != nil && st.Agent.Job.RequestID == tx.ID && st.Agent.Job.Phase == "preflight"
	})
	// Break the Agent journal before the tombstone is written.
	if err := os.Chmod(s.executionDir, 0500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(s.executionDir, 0700)
	close(adapter.preflightGate)
	// The refusal completes but its durable record cannot land; the
	// public progress explains the failure and no terminal is minted.
	var st NetworkState
	tocWait(t, 5*time.Second, "failed job surfaced while the journal is unwritable", func() bool {
		s, err := s.net.Status(context.Background())
		if err != nil {
			return false
		}
		st = s
		return s.Agent != nil && s.Agent.Job.RequestID == tx.ID && s.Agent.Job.Phase == "failed"
	})
	if st.Pending == nil || st.Pending.ID != tx.ID || st.Pending.Phase != state.Applying || len(st.Outcomes) != 0 {
		t.Fatalf("write error must not mint a terminal: %+v", st)
	}
	jsnap, err := s.canonical.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if jsnap.Pending == nil || jsnap.Pending.ID != tx.ID || len(jsnap.Outcomes) != 0 {
		t.Fatalf("engine journal must keep the verifiable phase: %+v", jsnap)
	}
	exec, err := s.execution.Snapshot()
	if err != nil {
		t.Fatalf("an unwritable tombstone must not poison the readable journal: %v", err)
	}
	if exec.Pending != nil || len(exec.Outcomes) != 0 {
		t.Fatalf("no receipt may exist while the write is failing: %+v", exec)
	}
	// Heal the directory: the deferred refusal record converges on the
	// next status poll and the engine adopts it by identity.
	if err := os.Chmod(s.executionDir, 0700); err != nil {
		t.Fatal(err)
	}
	tocWait(t, 5*time.Second, "deferred refusal converged after healing", func() bool {
		s, err := s.net.Status(context.Background())
		return err == nil && s.Pending == nil && len(s.Outcomes) == 1 && s.Outcomes[0].TransactionID == tx.ID && s.Outcomes[0].Result == "rolled-back"
	})
	if adapter.applies.Load() != 0 {
		t.Fatalf("no effects may run in the refusal scenario, got %d", adapter.applies.Load())
	}
	tocJournalsFreeOfBearer(t, s.canonicalDir, s.executionDir)
}

// ---------------------------------------------------------------------------
// 7. Operator cancellation of an admission the Agent never received:
// authenticated path tombstones and converges; the same request without
// the forwarded actor is refused and preserves the pending.
func TestTerminalOutcomeOperatorCancelAdmissionOnMissingRecord(t *testing.T) {
	adapter := &tocAdapter{}
	s := tocNewStack(t, adapter)
	tocNoGrace(t)
	s.dropApply.Store(true)
	snap, err := s.canonical.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	base := snap.Current.ID
	rid := tocID(t)
	tx, err := s.net.Apply(tocCtx(), tocCandidate(t, 70), base, "owner", "never delivered", 120, rid)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond)
	// Independent proof: the Agent journal holds no record at all.
	exec, err := s.execution.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if exec.Pending != nil || len(exec.Outcomes) != 0 {
		t.Fatalf("a dropped submission must leave no agent record: %+v", exec)
	}
	// Without the forwarded actor the cancellation is refused and the
	// pending survives verbatim.
	if err := s.net.Rollback(context.Background(), tx.ID); err == nil {
		t.Fatal("an unauthenticated rollback must be refused")
	}
	jsnap, _ := s.canonical.Snapshot()
	if jsnap.Pending == nil || jsnap.Pending.ID != tx.ID || len(jsnap.Outcomes) != 0 {
		t.Fatalf("refused cancellation must not touch the journal: %+v", jsnap)
	}
	// With the operator's forwarded authority the cancellation tombstones
	// the admission and the engine converges.
	if err := s.net.Rollback(tocCtx(), tx.ID); err != nil {
		t.Fatalf("authenticated rollback: %v", err)
	}
	tocWait(t, 5*time.Second, "operator cancel adoption", func() bool {
		st, err := s.net.Status(context.Background())
		return err == nil && st.Pending == nil && len(st.Outcomes) == 1 && st.Outcomes[0].TransactionID == tx.ID && st.Outcomes[0].Result == "rolled-back"
	})
	if adapter.applies.Load() != 0 {
		t.Fatalf("effects must stay at zero, got %d", adapter.applies.Load())
	}
}

// ---------------------------------------------------------------------------
// 8. Moved base with no agent record: the operator's authenticated
// rollback REFUSES (a single absence — retention eviction, host reset —
// never proves the transaction never reached the host, so no terminal
// is minted), the background reconcile publishes the honest
// recovery-required phase, and a delayed agent receipt resolves the
// pending by identity. Oracle evolution vs the 9879dae-cycle test of
// the same scenario: that test asserted the engine-side terminal that
// the reaccept-095d156 contract now forbids ("не закрывай транзакцию
// как доказанный rollback по одному отсутствию записи в ограниченной
// истории").
func TestTerminalOutcomeMovedBaseDivergencePublishesRecovery(t *testing.T) {
	adapter := &tocAdapter{}
	s := tocNewStack(t, adapter)
	tocNoGrace(t)
	snap, err := s.canonical.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	base := snap.Current.ID
	// The Agent advances out of band (its own controller, not the
	// Engine's submission path) and confirms, so its journal is again
	// recordless for new identities at the new base.
	c2, err := safeapply.Open(s.execution, s.adapter)
	if err != nil {
		t.Fatal(err)
	}
	otx, err := c2.Apply(base, tocCandidate(t, 80), "agent", "out-of-band advance", 2*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if err := c2.Confirm(otx.ID); err != nil {
		t.Fatal(err)
	}
	if err := c2.Close(); err != nil {
		t.Fatal(err)
	}
	// The engine journal now prepares a transaction whose base the
	// Agent has moved past; it was never submitted.
	tx, err := s.canonical.Prepare(base, tocCandidate(t, 81), "owner", "moved base")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.canonical.Transition(tx.ID, state.Applying, time.Time{}); err != nil {
		t.Fatal(err)
	}
	// Operator rollback refuses with the divergence explanation; no
	// outcome is fabricated in the engine journal.
	if _, err := s.cfg.Rollback(tocCtx(), tx.ID, ""); err == nil {
		t.Fatal("operator rollback on a moved base with no agent record must refuse")
	}
	jsnap, err := s.canonical.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if jsnap.Pending == nil || jsnap.Pending.ID != tx.ID {
		t.Fatalf("the pending must survive the refusal: %+v", jsnap)
	}
	for _, o := range jsnap.Outcomes {
		if o.TransactionID == tx.ID {
			t.Fatalf("no engine-side terminal may be minted from absence: %+v", o)
		}
	}
	// The background reconcile publishes recovery-required — a phase,
	// not a terminal: the Agent is reachable, holds no record, and its
	// base is neither the pending's base nor its candidate.
	tocWait(t, 5*time.Second, "recovery-required phase published", func() bool {
		st, err := s.net.Status(context.Background())
		return err == nil && st.Pending != nil && st.Pending.ID == tx.ID && st.Pending.Phase == state.RecoveryRequired
	})
	jsnap, err = s.canonical.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if len(jsnap.Outcomes) != 0 {
		t.Fatalf("recovery publication must not fabricate outcomes: %+v", jsnap.Outcomes)
	}
	last, _ := adapter.lastApply.Load().(string)
	if last != "" && mustDigest(t, json.RawMessage(last)) == mustDigest(t, tocCandidate(t, 81)) {
		t.Fatal("the stranded candidate must never reach the adapter")
	}
}

// 8c. Delayed delivery with a moved base, replayed as the real
// interleaving: the agent admitted and durably ROLLED BACK this very
// transaction (receipt retained in its bounded journal), and only
// afterwards did an out-of-band transaction move its current. The
// engine, having polled never in between, still shows the pending; the
// retained rolled-back receipt must be adoptable (it advances nothing)
// and free the queue. A retained COMMITTED receipt under the same
// conditions is NOT adoptable (adopting it would falsify the journal
// Current) — it publishes recovery-required instead.
func TestTerminalOutcomeDelayedDeliveryOnMovedBase(t *testing.T) {
	adapter := &tocAdapter{}
	s := tocNewStack(t, adapter)
	tocNoGrace(t)
	snap, err := s.canonical.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	base := snap.Current.ID

	// Agent-side history: admit tx for the engine identity, roll it
	// back durably, then let an out-of-band transaction advance the
	// current. The engine never polls in between.
	txID := tocID(t)
	c2, err := safeapply.Open(s.execution, s.adapter)
	if err != nil {
		t.Fatal(err)
	}
	dtx, err := c2.ApplyRequest(base, txID, tocCandidate(t, 81), "owner", "delayed delivery", 2*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if dtx.ID != txID {
		t.Fatalf("agent must admit the caller identity: %s != %s", dtx.ID, txID)
	}
	if err := c2.Rollback(dtx.ID); err != nil {
		t.Fatal(err)
	}
	if err := c2.Close(); err != nil {
		t.Fatal(err)
	}
	c3, err := safeapply.Open(s.execution, s.adapter)
	if err != nil {
		t.Fatal(err)
	}
	otx, err := c3.Apply(base, tocCandidate(t, 80), "agent", "out-of-band advance", 2*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if err := c3.Confirm(otx.ID); err != nil {
		t.Fatal(err)
	}
	if err := c3.Close(); err != nil {
		t.Fatal(err)
	}

	// Engine journal: the same transaction, never reconciled.
	tx, err := s.canonical.PrepareRequest(base, txID, tocCandidate(t, 81), "owner", "delayed delivery", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.canonical.Transition(tx.ID, state.Applying, time.Time{}); err != nil {
		t.Fatal(err)
	}
	// The retained rolled-back receipt is adoptable despite the moved
	// current: it proves the durable decision without advancing
	// anything.
	tocWait(t, 5*time.Second, "delayed rolled-back receipt adopted", func() bool {
		st, err := s.net.Status(context.Background())
		return err == nil && st.Pending == nil
	})
	jsnap, err := s.canonical.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, o := range jsnap.Outcomes {
		if o.TransactionID == txID && o.Result == "rolled-back" && o.Before == base {
			found = true
		}
	}
	if !found {
		t.Fatalf("adopted delayed receipt missing from the engine journal: %+v", jsnap.Outcomes)
	}
	// The watch's SeedCurrent retry now realigns the journal to the
	// agent's moved current (rolled-back outcomes only, empty History
	// - the designed post-divergence recovery). Perform that
	// realignment deterministically so the next stage does not race
	// the 1s tick (native witness at 99d0cd2: without it the second
	// prepare conflicts).
	agentNow, err := s.execution.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if err := s.canonical.SeedCurrent(agentNow.Current); err != nil {
		t.Fatalf("deterministic realign: %v", err)
	}

	// Same picture with a retained COMMITTED receipt: not adoptable
	// (the candidate is no longer the live revision; adopting would
	// falsify Current) — recovery-required is published instead, and
	// the committed receipt stays visible on the agent surface only.
	txID2 := tocID(t)
	c4, err := safeapply.Open(s.execution, s.adapter)
	if err != nil {
		t.Fatal(err)
	}
	curSnap, err := c4.Status()
	if err != nil {
		t.Fatal(err)
	}
	ctxTx, err := c4.ApplyRequest(curSnap.Current.ID, txID2, tocCandidate(t, 82), "owner", "delayed committed", 2*time.Minute)
	if err != nil {
		t.Fatalf("agent admission of the committed transaction: %v", err)
	}
	if err := c4.Confirm(ctxTx.ID); err != nil {
		t.Fatal(err)
	}
	if err := c4.Close(); err != nil {
		t.Fatal(err)
	}
	// A separate out-of-band transaction then moves the current past
	// the committed candidate, completing the moved-base picture.
	c5, err := safeapply.Open(s.execution, s.adapter)
	if err != nil {
		t.Fatal(err)
	}
	otx2, err := c5.Apply(tocCandidateRevision(t, 82), tocCandidate(t, 83), "agent", "second advance", 2*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if err := c5.Confirm(otx2.ID); err != nil {
		t.Fatal(err)
	}
	if err := c5.Close(); err != nil {
		t.Fatal(err)
	}
	_ = c4
	// The engine journal again carries the stale pending (its Current
	// was never advanced by the adopted events).
	tx2, err := s.canonical.PrepareRequest(agentNow.Current.ID, txID2, tocCandidate(t, 82), "owner", "delayed committed", nil)
	if err != nil {
		t.Fatalf("engine prepare against moved base: %v", err)
	}
	if err := s.canonical.Transition(tx2.ID, state.Applying, time.Time{}); err != nil {
		t.Fatal(err)
	}
	// Re-create the networking stack: its bootstrap sees the pending and
	// skips re-seed, and the watch publishes the divergence phase.
	n2, err := s.engine.EnableNetworking(s.canonical)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { n2.Close() })
	tocWait(t, 5*time.Second, "recovery-required for delayed committed", func() bool {
		st, err := n2.Status(context.Background())
		return err == nil && st.Pending != nil && st.Pending.ID == txID2 && st.Pending.Phase == state.RecoveryRequired
	})
	jsnap2, err := s.canonical.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range jsnap2.Outcomes {
		if o.TransactionID == txID2 {
			t.Fatalf("committed delayed receipt must not be fabricated into the engine journal: %+v", o)
		}
	}
}

// 8b. The candidate observed live on the agent (current == candidate)
// with no receipt is likewise NOT adoptable as committed: divergence
// phase, no fabricated terminal.
func TestTerminalOutcomeLiveCandidateWithoutReceiptIsRecovery(t *testing.T) {
	adapter := &tocAdapter{}
	s := tocNewStack(t, adapter)
	tocNoGrace(t)
	<-time.After(20 * time.Millisecond)
	snap, err := s.canonical.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	base := snap.Current.ID
	tx, err := s.canonical.Prepare(base, tocCandidate(t, 85), "owner", "live candidate")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.canonical.Transition(tx.ID, state.Applying, time.Time{}); err != nil {
		t.Fatal(err)
	}
	// Simulate: the host effect ran (adapter live == candidate) but no
	// receipt exists anywhere — the agent current is the candidate.
	s.adapter.live = tocCandidate(t, 85)
	c2, err := safeapply.Open(s.execution, s.adapter)
	if err != nil {
		t.Fatal(err)
	}
	_ = c2
	// The agent journal has no record; its Current is the placeholder —
	// emulate the base-moved-to-candidate picture by preparing a divergent
	// current via an out-of-band commit of the same candidate.
	otx, err := c2.Apply(base, tocCandidate(t, 85), "agent", "out-of-band same candidate", 2*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if err := c2.Confirm(otx.ID); err != nil {
		t.Fatal(err)
	}
	if err := c2.Close(); err != nil {
		t.Fatal(err)
	}
	// The agent journal now holds otx's receipt (its own identity), the
	// base moved to the candidate; our pending has no record. The
	// reconcile must publish recovery-required, never adopt committed
	// without a receipt bound to tx.ID.
	tocWait(t, 5*time.Second, "recovery-required for live candidate", func() bool {
		st, err := s.net.Status(context.Background())
		return err == nil && st.Pending != nil && st.Pending.ID == tx.ID && st.Pending.Phase == state.RecoveryRequired
	})
	jsnap, _ := s.canonical.Snapshot()
	for _, o := range jsnap.Outcomes {
		if o.TransactionID == tx.ID {
			t.Fatalf("no fabricated committed receipt: %+v", o)
		}
	}
}

// ---------------------------------------------------------------------------
// 9. Full public happy path through the Config surface (the exact
// backing of the CLI and dashboard calls): apply → awaiting → confirm →
// committed with a receipt, then rollback of the next transaction.
func TestTerminalOutcomePublicHappyPathAndCancel(t *testing.T) {
	adapter := &tocAdapter{}
	s := tocNewStack(t, adapter)
	snap, err := s.canonical.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	base := snap.Current.ID
	ctx := tocCtx()
	tx, err := s.cfg.Prepare(ctx, ConfigApplyRequest{RequestID: tocID(t), Expected: base, Candidate: tocCandidate(t, 90), Actor: "owner", Reason: "public happy path", Window: 120})
	if err != nil {
		t.Fatal(err)
	}
	tocWait(t, 5*time.Second, "public apply awaiting", func() bool {
		st, err := s.cfg.Status(ctx)
		return err == nil && st.Pending != nil && st.Pending.ID == tx.ID && st.Pending.Phase == string(state.AwaitingConfirmation)
	})
	out, err := s.cfg.Confirm(ctx, tx.ID)
	if err != nil {
		t.Fatal(err)
	}
	if out.Phase != "committed" || out.Receipt == nil || out.Receipt.NewRevision != tx.Candidate.ID {
		t.Fatalf("public confirm receipt diverged: %+v", out)
	}
	pub, err := s.cfg.Status(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if pub.Pending != nil || pub.Current.ID != tx.Candidate.ID || len(pub.History) == 0 {
		t.Fatalf("public status after commit diverged: %+v", pub)
	}
	// And the public rollback of the next transaction.
	tx2, err := s.cfg.Prepare(ctx, ConfigApplyRequest{RequestID: tocID(t), Expected: tx.Candidate.ID, Candidate: tocCandidate(t, 91), Actor: "owner", Reason: "public cancel", Window: 120})
	if err != nil {
		t.Fatal(err)
	}
	tocWait(t, 5*time.Second, "second public apply awaiting", func() bool {
		st, err := s.cfg.Status(ctx)
		return err == nil && st.Pending != nil && st.Pending.ID == tx2.ID
	})
	out2, err := s.cfg.Rollback(ctx, tx2.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if out2.Phase != "rolled-back" || out2.Receipt == nil || out2.Receipt.NewRevision != tx.Candidate.ID {
		t.Fatalf("public rollback receipt diverged: %+v", out2)
	}
	if adapter.applies.Load() != 2 || adapter.preflights.Load() != 2 {
		t.Fatalf("each transaction must run exactly once: applies=%d preflights=%d", adapter.applies.Load(), adapter.preflights.Load())
	}
}

// TestWatchRetriesStartupAdoptionAfterAgentLateStart pins the
// fresh-install startup race (witness at 51286a3 on duck-lab-a):
// bootstrap adoption runs once while the Agent is still starting, the
// journal keeps the placeholder Current, and every config surface
// conflicts forever (the old watch only polled when a pending
// existed). The watch must retry the SeedCurrent contract while no
// committed work exists, so a late-starting agent is adopted as soon
// as it answers.
func TestWatchRetriesStartupAdoptionAfterAgentLateStart(t *testing.T) {
	adapter := &tocAdapter{}
	s := tocNewStack(t, adapter)
	// Rebuild the engine networking while the Agent listener is DOWN:
	// the one-shot bootstrap cannot adopt, reproducing the race loser.
	s.net.Close()
	s.stopListener()
	n2, err := s.engine.EnableNetworking(s.canonical)
	if err != nil {
		t.Fatal(err)
	}
	s.net = n2
	if err := s.cfg.EnableNetworking(n2); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { n2.Close() })
	// The journal is still on the placeholder; surfaces conflict.
	snap, err := s.canonical.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	_ = snap
	// The Agent comes up late.
	time.Sleep(1200 * time.Millisecond)
	s.startListener()
	// The watch retry must adopt the Agent's Current without any
	// pending transaction and without fabricating history.
	tocWait(t, 8*time.Second, "watch adoption of the late agent", func() bool {
		st, err := s.net.Status(context.Background())
		return err == nil && st.Pending == nil && st.Reconciled
	})
	jsnap, err := s.canonical.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if len(jsnap.History) != 0 || jsnap.Pending != nil {
		t.Fatalf("adoption must not fabricate journal content: %+v", jsnap)
	}
	// The public surface serves the real revision now.
	cur, err := s.cfg.CurrentNetwork(tocCtx())
	if err != nil {
		t.Fatalf("current after late adoption: %v", err)
	}
	if cur.Revision == "" {
		t.Fatal("empty revision after adoption")
	}
}
