package engine

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/agent"
	"github.com/CrazyDuckLab/DuckOS/internal/network"
	"github.com/CrazyDuckLab/DuckOS/internal/safeapply"
	"github.com/CrazyDuckLab/DuckOS/internal/state"
)

// nextPhaseTowards returns the single legal transition step that
// moves `from` one step closer to `to`. The Agent's rollback
// chain walks Applying → RollingBack → RecoveryRequired; the
// store only accepts single-step edges, so the Engine must
// traverse the chain via intermediate RollingBack. An empty
// result means no legal edge reaches `to` from `from`.
func nextPhaseTowards(from, to state.Phase) state.Phase {
	if from == to {
		return ""
	}
	switch to {
	case state.AwaitingConfirmation:
		if from == state.Applying {
			return state.AwaitingConfirmation
		}
		return ""
	case state.RollingBack:
		// RollingBack is reachable from Prepared, Applying, or
		// any phase except RollingBack/RecoveryRequired itself.
		if from == state.Prepared || from == state.Applying {
			return state.RollingBack
		}
		return ""
	case state.RecoveryRequired:
		// RecoveryRequired is only reachable from RollingBack.
		// If we are still upstream of RollingBack, take that
		// edge first.
		if from == state.RollingBack {
			return state.RecoveryRequired
		}
		if from == state.Prepared || from == state.Applying {
			return state.RollingBack
		}
		return ""
	}
	return ""
}

// Networking owns canonical Engine intent. Agent owns execution/recovery;
// neither an RPC timeout nor a matching config digest is a commit receipt.
type Networking struct {
	mu       sync.Mutex
	store    *state.Store
	client   *http.Client
	ctx      context.Context
	cancel   context.CancelFunc
	done     chan struct{}
	requests sync.WaitGroup
	closed   bool
}

type NetworkState struct {
	Version    int                  `json:"version"`
	Current    state.Revision       `json:"current"`
	Pending    *state.Transaction   `json:"pending"`
	Outcomes   []state.Outcome      `json:"outcomes"`
	Agent      *agent.NetworkStatus `json:"agent,omitempty"`
	Reconciled bool                 `json:"reconciled"`
}

func (e *Engine) EnableNetworking(store *state.Store) (*Networking, error) {
	if store == nil {
		return nil, errors.New("canonical network store required")
	}
	snap, err := store.Snapshot()
	if err != nil {
		return nil, err
	}
	if _, err = network.Decode(snap.Current.Config); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	n := &Networking{store: store, client: e.client, ctx: ctx, cancel: cancel, done: make(chan struct{})}
	go n.bootstrap(store, snap)
	return n, nil
}

// bootstrap installs the Agent's Current revision as the canonical
// journal Current when no committed work has landed on the host
// (no Pending, no committed History). Rolled-back outcomes are
// tolerated; they are noise from rejected apply attempts against a
// placeholder Current that the engine is about to replace. The
// journal's placeholder Current.ID was the SHA-256 of the
// placeholder bytes, which never matched the Agent's startup
// Current — without this adoption the very first Prepare from the
// UI races against the Agent's startup state and always loses with
// HTTP 409 revision_conflict. After any successful Apply the
// History is non-empty and bootstrap becomes a no-op; the Agent's
// authoritative Current is the only durable baseline.
func (n *Networking) bootstrap(store *state.Store, snap state.Snapshot) {
	defer close(n.done)
	if snap.Pending != nil || len(snap.History) != 0 {
		// Either a transaction is in flight or the host has
		// already received a committed configuration. Do not
		// disturb the journal in either case.
		n.runWatch()
		return
	}
	// Borrow a short-lived context for the initial
	// adoption — the Engine has not provided a
	// long-lived one and the bootstrap is bounded.
	// Tests that construct Networking directly bypass
	// EnableNetworking and leave n.ctx nil; fall back to
	// context.Background() in that case so the bootstrap
	// helper stays safe to call from tests.
	parent := n.ctx
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()
	if remote, err := n.remoteStatus(ctx); err == nil && remote.Current.ID != "" && remote.Current.ID != snap.Current.ID {
		if err := store.SeedCurrent(remote.Current); err != nil {
			fmt.Fprintf(os.Stderr, "engine: bootstrap SeedCurrent failed: %v\n", err)
		}
	}
	n.runWatch()
}

// runWatch is the periodic Status poll that reconciles the
// journal with the Agent. Eagerly runs once at startup so the
// first user-visible transaction does not race against the
// Agent's boot state (the BD-001 syndrome caught in live
// qualification).
func (n *Networking) runWatch() {
	// Tests that construct Networking directly bypass
	// EnableNetworking and leave n.store / n.client / n.ctx
	// nil. The watcher is meaningless without them; signal
	// completion so the test goroutine unblocks.
	if n.store == nil || n.client == nil || n.ctx == nil {
		return
	}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	_, _ = n.Status(n.ctx)
	for {
		select {
		case <-n.ctx.Done():
			return
		case <-ticker.C:
			snap, err := n.store.Snapshot()
			if err != nil {
				continue
			}
			if snap.Pending != nil {
				_, _ = n.Status(n.ctx)
				continue
			}
			// Startup adoption retry (fresh-install witness 51286a3):
			// bootstrap adoption runs once and loses the race when the
			// Agent is still starting — the journal then sits on the
			// placeholder Current forever (config surfaces conflict).
			// While no committed work exists, keep retrying the same
			// SeedCurrent contract every tick; SeedCurrent itself
			// refuses once history or a committed outcome exists.
			if len(snap.History) == 0 {
				if remote, err := n.remoteStatus(n.ctx); err == nil && remote.Current.ID != "" && remote.Current.ID != snap.Current.ID {
					if err := n.store.SeedCurrent(remote.Current); err != nil {
						fmt.Fprintf(os.Stderr, "engine: watch SeedCurrent failed: %v\n", err)
					}
				}
			}
		}
	}
}

func (n *Networking) Close() {
	n.mu.Lock()
	n.closed = true
	n.cancel()
	n.mu.Unlock()
	<-n.done
	n.requests.Wait()
}

func (n *Networking) Apply(ctx context.Context, candidate json.RawMessage, expected, actor, reason string, window int, requestID string) (state.Transaction, error) {
	if _, err := network.Decode(candidate); err != nil {
		return state.Transaction{}, err
	}
	if window < 120 || window > 900 {
		return state.Transaction{}, errors.New("invalid confirmation window")
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.closed {
		return state.Transaction{}, state.ErrRecovery
	}
	// Caller-supplied requestID is durably admitted by the
	// canonical journal. A repeated Prepare with the same
	// requestID + same candidate returns the original
	// transaction outcome (idempotent dedup). A repeated
	// Prepare with the same requestID + different candidate
	// is rejected with ErrConflict — caller identity reuse
	// with a conflicting body is never silently admitted.
	tx, err := n.store.PrepareRequestWithWindow(expected, requestID, candidate, actor, reason, nil, window)
	if err != nil {
		return state.Transaction{}, err
	}
	if tx.Phase != state.Prepared && tx.Phase != state.Applying {
		return tx, nil
	}
	remote, err := n.remoteStatus(ctx)
	if err != nil {
		return state.Transaction{}, err
	}
	if remote.Current.ID != expected || (remote.Pending != nil && remote.Pending.ID != tx.ID) || (remote.Job.Phase == "preflight" && remote.Job.RequestID != tx.ID) {
		log.Printf("config-apply conflict tx=%.12s expected=%.12s agent-current=%.12s agent-pending=%v agent-job=%s/%.12s",
			tx.ID, expected, remote.Current.ID, remote.Pending != nil, remote.Job.Phase, remote.Job.RequestID)
		_ = n.store.Reconcile(state.Outcome{TransactionID: tx.ID, Before: tx.Before, Candidate: tx.Candidate.ID, Result: "rolled-back", CompletedAt: time.Now().UTC()})
		return state.Transaction{}, state.ErrConflict
	}
	if tx.Phase == state.Prepared {
		if err = n.store.Transition(tx.ID, state.Applying, time.Time{}); err != nil {
			return state.Transaction{}, err
		}
		tx.Phase = state.Applying
	} else {
		// An already-executing pending surfaced by the idempotent dedup
		// (same requestID admitted by an earlier call) must never be
		// replayed: this call carries no new admission decision and the
		// Agent owns exactly-once execution. Reconciliation keeps
		// driving the pending to its durable terminal.
		return tx, nil
	}
	input := agent.NetworkApply{RequestID: tx.ID, ExpectedRevision: expected, Candidate: tx.Candidate.Config, Actor: actor, Reason: reason, ConfirmSeconds: window, CreatedAt: tx.Candidate.CreatedAt}
	// The submission runs on the coordinator's own long-lived context,
	// but the caller's forwarded identity must ride it: capture the
	// token here and bind it onto the submission context.
	token, _ := forwardedToken(ctx)
	callCtx := n.ctx
	if token != "" {
		callCtx = context.WithValue(n.ctx, tokenContextKey{}, token)
	}
	n.requests.Add(1)
	go func() {
		defer n.requests.Done()
		// Exactly one submission. Reconciliation polls Agent after any response,
		// including a lost acknowledgement; it never blindly replays a write.
		_, _ = n.call(callCtx, "apply", input)
	}()
	return tx, nil
}

func (n *Networking) Status(ctx context.Context) (NetworkState, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.closed {
		return NetworkState{}, state.ErrRecovery
	}
	remote, err := n.remoteStatus(ctx)
	if err != nil {
		return NetworkState{}, err
	}
	if err = n.reconcile(remote); err != nil {
		return NetworkState{}, err
	}
	snap, err := n.store.Snapshot()
	if err != nil {
		return NetworkState{}, err
	}
	if snap.Pending != nil {
		snap.Pending.Recovery = nil
	}
	return NetworkState{Version: 1, Current: snap.Current, Pending: snap.Pending, Outcomes: snap.Outcomes, Agent: &remote, Reconciled: snap.Pending == nil && snap.Current.ID == remote.Current.ID}, nil
}

func (n *Networking) Confirm(ctx context.Context, id string) error {
	return n.control(ctx, id, "confirm")
}
func (n *Networking) Rollback(ctx context.Context, id string) error {
	return n.control(ctx, id, "rollback")
}

// admissionAbsenceGrace is how long the Engine waits after admission
// before an operator rollback may treat a validated Agent receipt with
// no record of the transaction as proof of non-admission. Within the
// grace the submission may still be settling on the Agent; after it,
// any real admission is durably visible (the Agent journals the
// transaction before any host effect).
var admissionAbsenceGrace = 65 * time.Second

// agentJobActive reports whether the Agent's bounded progress shows a
// still-running job for the transaction — an active preflight, capture
// or apply refuses cancellation.
func agentJobActive(job safeapply.Job, id string) bool {
	if job.RequestID != id {
		return false
	}
	switch job.Phase {
	case "", "failed", "resolved":
		return false
	}
	return true
}

func (n *Networking) control(ctx context.Context, id, operation string) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.closed || !state.ValidTransactionID(id) {
		return state.ErrConflict
	}
	snap, err := n.store.Snapshot()
	if err != nil {
		return err
	}
	if snap.Pending == nil || snap.Pending.ID != id {
		return state.ErrConflict
	}
	skipAgentCall := false
	if operation == "rollback" {
		// Terminal-outcome contract, operator branch (P1): with a validated
		// Agent receipt that holds no record of this admission, a live
		// rollback op would only 409 — the Agent never admitted the
		// request. After the grace period the absence is durable proof of
		// non-admission (the Agent journals every admission before any
		// host effect). The operator's forwarded authority — carried on
		// ctx by the public API, never the engine's background context —
		// asks the Agent to persist the admission tombstone, and the
		// receipt is then adopted below like any other outcome. If the
		// base revision moved on, the Agent journal cannot record a
		// refusal against the original admission anymore; the operator's
		// authenticated request then records the engine-side terminal
		// directly: no agent record plus a moved base proves the
		// transaction never reached the host.
		remote, err := n.remoteStatus(ctx)
		if err != nil {
			return err
		}
		p := snap.Pending
		receipt := false
		for _, o := range remote.Outcomes {
			if o.TransactionID == id {
				receipt = true
				break
			}
		}
		if !receipt && remote.Pending == nil && !agentJobActive(remote.Job, id) && time.Since(p.Candidate.CreatedAt) >= admissionAbsenceGrace {
			if remote.Current.ID == p.Before {
				input := agent.NetworkApply{RequestID: p.ID, ExpectedRevision: p.Before, Candidate: p.Candidate.Config, Actor: p.Candidate.Actor, Reason: p.Candidate.Reason, ConfirmSeconds: 120, CreatedAt: p.Candidate.CreatedAt}
				if _, err := n.call(ctx, "cancel-admission", input); err != nil {
					return fmt.Errorf("admission cancel refused; transaction remains %s", p.Phase)
				}
				skipAgentCall = true
			} else {
				// The base moved and the Agent journal holds no record of
				// this transaction. Bounded retention, a host reset or a
				// reinstall can all produce that single absence — none of
				// them PROVES the transaction never reached the host, so
				// no terminal is minted here (a fabricated rolled-back
				// would lie if the candidate is actually live). The
				// pending keeps its verifiable phase; the background
				// reconcile publishes recovery-required while this
				// divergence stands, and only a real Agent receipt
				// resolves it.
				return fmt.Errorf("agent holds no record of %s and its base moved to %s; transaction remains %s pending operator recovery", id, shortRev(remote.Current.ID), p.Phase)
			}
		} else if receipt {
			// The Agent's journal already answers for this identity; do
			// not ask it to roll back a transaction it no longer holds.
			skipAgentCall = true
		}
	}
	if !skipAgentCall {
		data, err := n.call(ctx, operation, map[string]string{"transactionId": id})
		if err != nil {
			return err
		}
		_ = data
	}
	// Poll the Agent's status until the canonical journal is
	// reconciled — the Agent's control handler runs the actual
	// rollback/confirm in a goroutine; we must wait for the
	// outcome to land in remote.Outcomes before the canonical
	// Pending record is cleared and an outcome is appended.
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		// Re-read canonical Pending each iteration: reconcile
		// may have cleared it.
		currentSnap, _ := n.store.Snapshot()
		if currentSnap.Pending == nil || currentSnap.Pending.ID != id {
			return nil
		}
		remote, err := n.remoteStatus(ctx)
		if err != nil {
			break
		}
		_ = n.reconcile(remote)
		time.Sleep(50 * time.Millisecond)
	}
	return nil
}

func (n *Networking) reconcile(remote agent.NetworkStatus) error {
	snap, err := n.store.Snapshot()
	if err != nil {
		return err
	}
	p := snap.Pending
	if p == nil {
		if remote.Current.ID != snap.Current.ID || remote.Pending != nil {
			return state.ErrConflict
		}
		return nil
	}
	for _, o := range remote.Outcomes {
		if o.TransactionID != p.ID {
			continue
		}
		want := o.Before
		if o.Result == "committed" {
			want = o.Candidate
		}
		if remote.Pending != nil {
			return state.ErrConflict
		}
		if remote.Current.ID != want {
			// Delayed delivery: the receipt is retained while later
			// transactions moved the live current. A durable rolled-back
			// decision is adoptable as-is (it advances nothing); a
			// committed decision cannot be adopted without falsifying
			// the journal Current (the candidate is no longer the live
			// revision), so the divergence phase is published and only
			// the receipt itself remains the evidence.
			if o.Result == "rolled-back" {
				return n.store.Reconcile(o)
			}
			if p.Phase != state.RecoveryRequired {
				if err := n.walkToRecoveryRequired(p.ID, p.Phase); err != nil {
					return err
				}
			}
			return nil
		}
		return n.store.Reconcile(o)
	}
	// Divergence phase publication: evaluate BEFORE the base-equality
	// conflict so a moved base publishes recovery-required instead of an
	// unresolvable status error. See divergenceApplies for the picture.
	if remote.Current.ID != p.Before && time.Since(p.Candidate.CreatedAt) >= admissionAbsenceGrace && n.divergenceApplies(remote, p) {
		if p.Phase != state.RecoveryRequired {
			if err := n.walkToRecoveryRequired(p.ID, p.Phase); err != nil {
				return err
			}
		}
		return nil
	}
	if remote.Current.ID != p.Before {
		return state.ErrConflict
	}
	if remote.Pending != nil {
		if remote.Pending.ID != p.ID || remote.Pending.Before != p.Before || remote.Pending.Candidate.ID != p.Candidate.ID {
			return state.ErrConflict
		}
		// Forward-sync the phase the Agent has advanced to so the
		// canonical journal mirrors the host state. The Agent may
		// walk the transition chain faster than the Engine polls,
		// e.g. Applying → RollingBack → RecoveryRequired; the
		// store only allows single-step transitions, so we must
		// step the Engine's view through the intermediate phases
		// until it reaches the Agent's authoritative phase.
		for p.Phase != state.Phase(remote.Pending.Phase) || !p.Deadline.Equal(remote.Pending.Deadline) {
			next := nextPhaseTowards(p.Phase, state.Phase(remote.Pending.Phase))
			if next == "" {
				return errors.New("engine cannot mirror agent phase transition")
			}
			deadline := remote.Pending.Deadline
			if next != state.AwaitingConfirmation {
				deadline = time.Time{}
			}
			if err := n.store.Transition(p.ID, next, deadline); err != nil {
				return err
			}
			s, err := n.store.Snapshot()
			if err != nil {
				return err
			}
			p = s.Pending
		}
		return nil
	}
	// No durable Agent receipt for this transaction: absence is never an
	// abort receipt, and the engine's background loop holds no operator
	// authority to mint one (P1 terminal-outcome contract). The pending
	// keeps its last verifiable phase until the Agent's journal yields a
	// matching receipt, or an operator resolves the admission through the
	// authenticated control path (Networking.Rollback). An active or
	// failed in-memory job is progress, not evidence of a host outcome.
	//
	return nil
}

// divergenceApplies reports whether the validated Agent status shows
// the recordless-divergence picture: no outcome for the pending, no
// agent-side pending, no running job, and a base that moved. The
// candidate observed live without our receipt is the same divergence —
// revision ids are content digests, so a byte-identical candidate
// committed by another transaction presents the identical picture.
// Neither case proves OUR transaction's outcome (retention eviction,
// host reset and reinstall all present it), so nothing terminal is
// minted; recovery-required is the publishable factual phase.
func (n *Networking) divergenceApplies(remote agent.NetworkStatus, p *state.Transaction) bool {
	if remote.Pending != nil || agentJobActive(remote.Job, p.ID) {
		return false
	}
	for _, o := range remote.Outcomes {
		if o.TransactionID == p.ID {
			return false
		}
	}
	return true
}

// walkToRecoveryRequired steps the canonical pending through the legal
// single-step edges to the recovery-required phase.
func (n *Networking) walkToRecoveryRequired(id string, phase state.Phase) error {
	for {
		next := nextPhaseTowards(phase, state.RecoveryRequired)
		if next == "" {
			return nil
		}
		if err := n.store.Transition(id, next, time.Time{}); err != nil {
			return err
		}
		s, err := n.store.Snapshot()
		if err != nil {
			return err
		}
		if s.Pending == nil {
			return nil
		}
		phase = s.Pending.Phase
		if phase == state.RecoveryRequired {
			return nil
		}
	}
}

// shortRev bounds a revision id for operator-facing messages.
func shortRev(id string) string {
	if len(id) > 12 {
		return id[:12]
	}
	return id
}

// reconcileFromOutcome lets the Config surface ask the
// verified Networking coordinator to apply a single outcome
// receipt. The receipt must originate from the Agent (the
// Config surface refuses caller-supplied receipts); this
// helper exists so the public ApplyOutcome adapter can
// update the journal after a Confirm/Rollback succeeded.
func (n *Networking) reconcileFromOutcome(o state.Outcome) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.closed {
		return state.ErrRecovery
	}
	snap, err := n.store.Snapshot()
	if err != nil {
		return err
	}
	if snap.Pending == nil {
		return state.ErrConflict
	}
	return n.store.Reconcile(o)
}

func (n *Networking) remoteStatus(ctx context.Context) (agent.NetworkStatus, error) {
	data, err := n.call(ctx, "status", nil)
	if err != nil {
		return agent.NetworkStatus{}, err
	}
	var status agent.NetworkStatus
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if d.Decode(&status) != nil || d.Decode(new(any)) != io.EOF || status.Version != 1 || len(status.Outcomes) > 32 || len(status.Current.Config) > state.MaxConfigBytes {
		return status, errors.New("invalid network Agent response")
	}
	if !validNetworkRevision(status.Current) {
		return status, errors.New("invalid Agent network configuration")
	}
	if p := status.Pending; p != nil {
		if len(p.Recovery) > 0 || !state.ValidTransactionID(p.ID) || p.Before != status.Current.ID || p.Candidate.ID == p.Before || !validNetworkRevision(p.Candidate) {
			return status, errors.New("invalid public Agent transaction")
		}
		switch p.Phase {
		case state.Prepared, state.Applying, state.RollingBack, state.RecoveryRequired:
		case state.AwaitingConfirmation:
			if p.Deadline.IsZero() {
				return status, errors.New("missing Agent confirmation deadline")
			}
		default:
			return status, errors.New("invalid Agent transaction phase")
		}
	}
	seen := make(map[string]bool)
	for _, o := range status.Outcomes {
		if !state.ValidTransactionID(o.TransactionID) || seen[o.TransactionID] || !validRevisionID(o.Before) || !validRevisionID(o.Candidate) || o.Before == o.Candidate || o.CompletedAt.IsZero() || (o.Result != "committed" && o.Result != "rolled-back") {
			return status, errors.New("invalid Agent outcome receipt")
		}
		seen[o.TransactionID] = true
	}
	if j := status.Job; (j.RequestID != "" && !state.ValidTransactionID(j.RequestID)) || (j.TransactionID != "" && !state.ValidTransactionID(j.TransactionID)) || len(j.Phase) > 32 || len(j.Error) > 256 || (j.CandidateRevision != "" && !validRevisionID(j.CandidateRevision)) {
		return status, errors.New("invalid Agent progress")
	}
	return status, nil
}

func validRevisionID(id string) bool {
	b, err := hex.DecodeString(id)
	return err == nil && len(b) == sha256.Size && hex.EncodeToString(b) == id
}

func validNetworkRevision(r state.Revision) bool {
	if len(r.Config) > state.MaxConfigBytes || r.CreatedAt.IsZero() || len(r.Actor) == 0 || len(r.Actor) > 128 || len(r.Reason) == 0 || len(r.Reason) > 512 {
		return false
	}
	digest := sha256.Sum256(r.Config)
	if hex.EncodeToString(digest[:]) != r.ID {
		return false
	}
	_, err := network.Decode(r.Config)
	return err == nil
}

func (n *Networking) call(ctx context.Context, operation string, input any) ([]byte, error) {
	method := http.MethodGet
	var body []byte
	if input != nil {
		method = http.MethodPost
		var err error
		body, err = json.Marshal(input)
		if err != nil {
			return nil, err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://agent"+agent.NetworkPrefix+operation, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if input != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	// The Agent re-authorizes the mutation operations against the
	// forwarded operator identity; an unauthenticated mutation is
	// refused there (F3). Reads stay on the root-only IPC surface.
	if token, ok := forwardedToken(ctx); ok {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	response, err := n.client.Do(req)
	if err != nil {
		return nil, errors.New("network Agent unavailable; outcome must be reconciled")
	}
	defer response.Body.Close()
	if response.StatusCode != 200 && response.StatusCode != 202 {
		return nil, errors.New("network Agent rejected request; inspect transaction status")
	}
	if response.Header.Get("Content-Type") != "application/json" {
		return nil, errors.New("invalid network Agent content type")
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, (1<<20)+1))
	if err != nil || len(data) > 1<<20 {
		return nil, errors.New("network Agent response exceeds limits")
	}
	return data, nil
}
