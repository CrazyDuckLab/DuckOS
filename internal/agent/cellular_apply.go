// agent/cellular_apply.go: the journal-first cellular Safe Apply
// service.
//
//	PUBLIC -> Engine.CellularProxy -> Agent IPC -> CellularApplyService
//	       -> safeapply.Worker -> safeapply.Controller (own durable
//	       journal) -> cellularApplyAdapter -> gated mmcli convergence
//
// A production connect or disconnect is a transaction over a durable
// intent document: the candidate is a cellular.Intent, the previous
// connection state is captured as recovery evidence, the apply drives
// mmcli through the secret-free argv boundary, the readback must prove
// the committed bearer state, and the change stays pending until the
// operator confirms inside the bounded window — otherwise the
// controller restores the captured connection state automatically.
// The committed intent is the reconciler's authority: a committed
// disconnect keeps the bearer down across restarts, a committed
// connect keeps the profile up with bounded backoff.
package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/cellular"
	"github.com/CrazyDuckLab/DuckOS/internal/safeapply"
	"github.com/CrazyDuckLab/DuckOS/internal/state"
)

// CellularConfirmWindow is the confirmation window for bearer
// admissions.
const CellularConfirmWindow = 300 * time.Second

// cellularApplyAdapter is the safeapply.Adapter over the modem
// lifecycle. The candidate document is a cellular.Intent.
type cellularApplyAdapter struct {
	control *ModemControl
}

func (a *cellularApplyAdapter) decode(doc json.RawMessage) (cellular.Intent, error) {
	return cellular.ParseIntent(doc)
}

// Preflight validates the intent without touching the modem: the
// plan must be loadable and, for a connected intent, the profile must
// pass every pre-exec refusal (membership, enabled, argv-safe APN,
// no credential-bearing auth).
func (a *cellularApplyAdapter) Preflight(_ context.Context, _ /*current*/, candidate json.RawMessage) error {
	intent, err := a.decode(candidate)
	if err != nil {
		return err
	}
	if intent.Desired != cellular.IntentConnected {
		return nil
	}
	plan, err := cellular.LoadPlan(a.control.Dir)
	if err != nil {
		return fmt.Errorf("cellular: plan is unavailable: %w", err)
	}
	_, err = a.control.validateProfileForConnect(plan, intent.Profile)
	return err
}

// cellularHostEvidence is the durable before-state.
type cellularHostEvidence struct {
	// WasConnected is the observed state before the apply.
	WasConnected bool   `json:"wasConnected"`
	State        string `json:"state,omitempty"`
}

func (a *cellularApplyAdapter) Capture(ctx context.Context, _ /*current*/, _ /*candidate*/ json.RawMessage) (json.RawMessage, error) {
	st, err := a.control.Status(ctx)
	if err != nil {
		return nil, fmt.Errorf("cellular: status observation failed before apply: %w", err)
	}
	return json.Marshal(cellularHostEvidence{WasConnected: st.State == cellular.StateConnected, State: string(st.State)})
}

// Apply drives the modem to the intent. Errors abort the transaction
// and the controller replays the captured restore.
func (a *cellularApplyAdapter) Apply(ctx context.Context, _ /*current*/, candidate json.RawMessage) error {
	intent, err := a.decode(candidate)
	if err != nil {
		return err
	}
	switch intent.Desired {
	case cellular.IntentConnected:
		_, err = a.control.ConnectTransaction(ctx, intent.Profile)
	case cellular.IntentDisconnected:
		_, err = a.control.DisconnectTransaction(ctx)
	default:
		err = fmt.Errorf("cellular: intent desired %q is not actionable", intent.Desired)
	}
	return err
}

// Verify proves the committed state against the live modem.
func (a *cellularApplyAdapter) Verify(ctx context.Context, candidate json.RawMessage) error {
	intent, err := a.decode(candidate)
	if err != nil {
		return err
	}
	st, err := a.control.Status(ctx)
	if err != nil {
		return fmt.Errorf("cellular: verify failed: status observation error: %w", err)
	}
	switch intent.Desired {
	case cellular.IntentConnected:
		if st.State != cellular.StateConnected {
			return fmt.Errorf("cellular: verify failed: modem state is %q, not connected", st.State)
		}
		// A connected bearer must prove a real data interface; a
		// modem that reports connected without any net port is not
		// provable traffic path.
		if st.Interface == "" {
			return errors.New("cellular: verify failed: connected modem reports no network interface")
		}
	case cellular.IntentDisconnected:
		if st.State == cellular.StateConnected || st.State == cellular.StateConnecting {
			return fmt.Errorf("cellular: verify failed: bearer still %q after disconnect", st.State)
		}
	}
	return nil
}

// Restore refuses without captured evidence (journal predates RC3).
func (a *cellularApplyAdapter) Restore(_ context.Context, _, _ json.RawMessage) error {
	return errors.New("cellular: restore without captured evidence is refused; local recovery required")
}

// RestoreCaptured replays the inverse from the journaled evidence.
func (a *cellularApplyAdapter) RestoreCaptured(ctx context.Context, _ /*before*/, candidate json.RawMessage, recovery json.RawMessage) error {
	var ev cellularHostEvidence
	if err := json.Unmarshal(recovery, &ev); err != nil {
		return fmt.Errorf("cellular: recovery evidence is unreadable: %w", err)
	}
	st, serr := a.control.Status(ctx)
	if serr != nil {
		return fmt.Errorf("cellular: status observation failed during restore: %w", serr)
	}
	connected := st.State == cellular.StateConnected
	switch {
	case connected == ev.WasConnected:
		return nil
	case ev.WasConnected && !connected:
		// The apply disconnected a live bearer; reconnect best
		// effort (the profile may have gone away — that refusal is
		// the honest outcome).
		if _, err := a.control.ConnectTransaction(ctx, ""); err != nil {
			return fmt.Errorf("cellular: restore could not reconnect the bearer: %w", err)
		}
		return nil
	default:
		// The apply connected; tear it back down.
		if _, err := a.control.DisconnectTransaction(ctx); err != nil {
			return fmt.Errorf("cellular: restore could not disconnect the bearer: %w", err)
		}
		return nil
	}
}

// CellularApplyService is the journal-first bearer manager served
// over IPC.
type CellularApplyService struct {
	mu         sync.Mutex
	closed     bool
	controller *safeapply.Controller
	worker     *safeapply.Worker
	control    *ModemControl
	Access     UPnPAccess
}

// NewCellularApplyService opens the durable intent journal (creating
// the store with an empty disconnected baseline on first boot — a
// fresh journal never implies an auto-connect) and wires the worker.
// Crash recovery of an interrupted transaction is the controller's
// startup behaviour.
func NewCellularApplyService(storeDir string, control *ModemControl, acc UPnPAccess) (*CellularApplyService, error) {
	if control == nil {
		return nil, errors.New("cellular: apply service requires the modem control host")
	}
	if err := os.MkdirAll(storeDir, 0o700); err != nil {
		return nil, fmt.Errorf("cellular: store dir: %w", err)
	}
	validate := func(raw json.RawMessage) error {
		_, err := cellular.ParseIntent(raw)
		return err
	}
	var store *state.Store
	var err error
	baseline, _ := cellular.EncodeIntent(cellular.Intent{SchemaVersion: cellular.SchemaVersion, Desired: cellular.IntentDisconnected})
	if _, statErr := os.Stat(filepath.Join(storeDir, "state.json")); statErr == nil {
		store, err = state.OpenExisting(storeDir, validate)
	} else {
		store, err = state.Open(storeDir, baseline, validate)
	}
	if err != nil {
		return nil, fmt.Errorf("cellular: open store: %w", err)
	}
	adapter := &cellularApplyAdapter{control: control}
	controller, err := safeapply.Open(store, adapter)
	if err != nil {
		_ = store.Close()
		return nil, fmt.Errorf("cellular: open controller: %w", err)
	}
	return &CellularApplyService{
		controller: controller,
		worker:     safeapply.NewWorker(controller),
		control:    control,
		Access:     acc,
	}, nil
}

// Close stops the worker/controller (agent shutdown path).
func (s *CellularApplyService) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	s.mu.Unlock()
	s.worker.Close()
	_ = s.controller.Close()
}

// ErrCellularNoChange marks an intent identical to the committed one:
// the desired state already holds, so no transaction is admitted.
var ErrCellularNoChange = errors.New("cellular: the committed intent already matches the request")

// Apply admits a connect or disconnect intent as a transaction.
func (s *CellularApplyService) Apply(ctx context.Context, intent cellular.Intent, actor, reason string) (safeapply.Job, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return safeapply.Job{}, errors.New("cellular: apply service is closed")
	}
	candidate, err := cellular.EncodeIntent(intent)
	if err != nil {
		return safeapply.Job{}, fmt.Errorf("cellular: candidate encode failed: %w", err)
	}
	snap, err := s.controller.Status()
	if err != nil {
		return safeapply.Job{}, err
	}
	if string(snap.Current.Config) == string(candidate) {
		return safeapply.Job{}, ErrCellularNoChange
	}
	return s.worker.SubmitRequest(snap.Current.ID, "", candidate, actor, reason, CellularConfirmWindow)
}

// Confirm commits the pending intent after a fresh Verify.
func (s *CellularApplyService) Confirm(transactionID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errors.New("cellular: apply service is closed")
	}
	return s.controller.Confirm(transactionID)
}

// Rollback restores the captured connection state.
func (s *CellularApplyService) Rollback(transactionID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errors.New("cellular: apply service is closed")
	}
	return s.controller.Rollback(transactionID)
}

// currentIntent returns the committed intent and revision.
func (s *CellularApplyService) currentIntent() (cellular.Intent, string, error) {
	snap, err := s.controller.Status()
	if err != nil {
		return cellular.Intent{}, "", err
	}
	intent, err := cellular.ParseIntent(snap.Current.Config)
	if err != nil {
		return cellular.Intent{}, "", fmt.Errorf("%w: %v", ErrCellularJournalCorrupt, err)
	}
	return intent, snap.Current.ID, nil
}

// ErrCellularJournalCorrupt marks an unreadable intent journal.
var ErrCellularJournalCorrupt = errors.New("cellular: durable intent journal is corrupt")

// DesiredIntent returns the durably committed intent the reconciler
// converges to.
func (s *CellularApplyService) DesiredIntent() (cellular.Intent, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return cellular.Intent{}, errors.New("cellular: apply service is closed")
	}
	intent, _, err := s.currentIntent()
	return intent, err
}

// Transaction returns the bounded operator view of the pending
// transaction (nil when nothing is pending).
func (s *CellularApplyService) Transaction() (*cellular.TxState, int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, 0, errors.New("cellular: apply service is closed")
	}
	job, _, err := s.worker.Status()
	if err != nil {
		return nil, 0, err
	}
	if job.TransactionID == "" {
		switch job.Phase {
		case "preflight", "failed":
			return &cellular.TxState{Phase: job.Phase}, int(CellularConfirmWindow.Seconds()), nil
		}
		return nil, int(CellularConfirmWindow.Seconds()), nil
	}
	switch job.Phase {
	case "committed", "rolled-back":
		return nil, int(CellularConfirmWindow.Seconds()), nil
	}
	return &cellular.TxState{ID: job.TransactionID, Phase: job.Phase}, int(CellularConfirmWindow.Seconds()), nil
}

// ensure compile-time contract.
var (
	_ safeapply.Adapter         = (*cellularApplyAdapter)(nil)
	_ safeapply.SnapshotAdapter = (*cellularApplyAdapter)(nil)
)
