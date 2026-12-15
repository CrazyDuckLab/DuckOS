// agent/wifi_apply.go: the journal-first Wi-Fi Safe Apply service.
//
//	PUBLIC -> Engine.WifiProxy -> Agent IPC -> WifiApplyService
//	       -> safeapply.Worker -> safeapply.Controller (own durable
//	       journal) -> wifiApplyAdapter -> gated hostapd convergence
//
// This closes the RC2 "radio activation requires canonical Safe Apply"
// gap. Every AP activation is a transaction: the candidate plan is
// validated against the real radio capability and the journaled
// network plan (LAN bridge attachment) before anything is written, the
// previous hostapd configuration bytes and unit state are captured as
// durable recovery evidence, the apply converges the managed unit, the
// readback must match the rendered candidate byte-for-byte, and the
// change stays pending until the operator confirms it inside the
// bounded window — otherwise the controller rolls the runtime back
// automatically. An interrupted transaction (crash, reboot) replays
// its rollback at the next startup through safeapply.Open.
//
// The candidate document is the canonical wifi.Topology wire JSON, so
// the journal's "current" is always a complete plan and never an
// intent fragment.
package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/safeapply"
	"github.com/CrazyDuckLab/DuckOS/internal/state"
	"github.com/CrazyDuckLab/DuckOS/internal/wifi"
)

// WifiConfirmWindow is the confirmation window for radio
// admissions. It matches the firewall and network windows: long
// enough to test a phone association, short enough to limit a
// lock-out.
const WifiConfirmWindow = 300 * time.Second

// ErrWifiJournalCorrupt marks an unreadable durable journal. The
// service refuses to drive the radio on a corrupt journal: a radio
// whose history is unknown is not a safe radio.
var ErrWifiJournalCorrupt = errors.New("wifi: durable apply journal is corrupt")

// ErrWifiNoChange marks a draft identical to the committed plan: the
// runtime already runs this candidate, so no transaction is admitted.
var ErrWifiNoChange = errors.New("wifi: the committed plan already matches the draft")

// wifiApplyAdapter is the safeapply.Adapter over the managed hostapd
// unit. current/candidate documents are wifi.Topology wire JSON.
type wifiApplyAdapter struct {
	control *WifiControlHost
}

func (a *wifiApplyAdapter) decode(doc json.RawMessage) (wifi.Topology, error) {
	return wifi.ParseTopology(doc)
}

// Preflight validates the candidate without touching the host:
// capability gate, LAN bridge attachment and render must all succeed.
// Passphrases are resolved in memory and discarded; nothing is
// materialised.
func (a *wifiApplyAdapter) Preflight(ctx context.Context, _ /*current*/, candidate json.RawMessage) error {
	top, err := a.decode(candidate)
	if err != nil {
		return err
	}
	_, err = a.control.PreflightCandidate(ctx, top)
	return err
}

// wifiHostEvidence is the durable before-state captured before the
// first mutation. The rendered configuration bytes are the secret-
// bearing material already at rest in /etc/duckos/hostapd.conf; they
// are stored inside the journal (0600, private agent state) exactly
// like the configuration itself.
type wifiHostEvidence struct {
	// Config is the previous rendered hostapd.conf, nil when absent.
	Config []byte `json:"config,omitempty"`
	// Existed records the presence tri-state for RestoreConfig.
	Existed bool `json:"existed"`
	// UnitActive is the observed unit state before the apply.
	UnitActive bool `json:"unitActive"`
}

func (a *wifiApplyAdapter) Capture(ctx context.Context, _ /*current*/, _ /*candidate*/ json.RawMessage) (json.RawMessage, error) {
	if a.control.Service == nil {
		return nil, errors.New("wifi: privileged hostapd boundary is not wired on this host")
	}
	snap, err := a.control.Service.Observe(ctx)
	if err != nil {
		return nil, fmt.Errorf("wifi: unit observation failed before apply: %w", err)
	}
	conf, existed, err := a.control.Service.CurrentConfig()
	if err != nil {
		return nil, fmt.Errorf("wifi: configuration readback failed before apply: %w", err)
	}
	if existed && len(conf) == 0 {
		return nil, errors.New("wifi: existing configuration read back empty before apply")
	}
	ev := wifiHostEvidence{UnitActive: snap.Active}
	if existed {
		ev.Config = conf
		ev.Existed = true
	}
	return json.Marshal(ev)
}

// Apply converges the managed unit to the candidate plan. Any error
// aborts the transaction and the controller replays the captured
// restore.
func (a *wifiApplyAdapter) Apply(ctx context.Context, _ /*current*/, candidate json.RawMessage) error {
	top, err := a.decode(candidate)
	if err != nil {
		return err
	}
	_, _, err = a.control.applyTopology(ctx, top)
	return err
}

// Verify proves the committed state: the managed configuration must
// equal the deterministic render of the candidate and the unit must
// run exactly when the candidate carries a runnable AP. Observation
// failures are errors, never a silent pass.
func (a *wifiApplyAdapter) Verify(ctx context.Context, candidate json.RawMessage) error {
	top, err := a.decode(candidate)
	if err != nil {
		return err
	}
	if a.control.Service == nil {
		return errors.New("wifi: privileged hostapd boundary is not wired on this host")
	}
	rendered, err := a.control.renderCandidate(ctx, top)
	if err != nil {
		// The candidate became unsupported between apply and confirm
		// (radio removed, passphrase revoked). Fail closed.
		return fmt.Errorf("wifi: verify failed: %w", err)
	}
	conf, existed, err := a.control.Service.CurrentConfig()
	if err != nil {
		return fmt.Errorf("wifi: verify failed: configuration readback error: %w", err)
	}
	snap, err := a.control.Service.Observe(ctx)
	if err != nil {
		return fmt.Errorf("wifi: verify failed: unit observation error: %w", err)
	}
	if len(rendered) == 0 {
		if existed {
			return errors.New("wifi: verify failed: secret-bearing configuration still present after empty apply")
		}
		if snap.Active {
			return errors.New("wifi: verify failed: unit still running after empty apply")
		}
		return nil
	}
	if !existed {
		return errors.New("wifi: verify failed: rendered configuration absent after apply")
	}
	if string(conf) != string(rendered) {
		return errors.New("wifi: verify failed: committed configuration does not match the candidate")
	}
	if !snap.Active {
		return errors.New("wifi: verify failed: unit is not running after apply")
	}
	return nil
}

// Restore refuses: without captured evidence the before-state is
// unknown and the adapter will not guess. The controller only calls
// Restore when no SnapshotAdapter evidence exists, which for this
// service means the journal predates the RC3 upgrade; refusing is the
// honest behaviour and latches recovery_required.
func (a *wifiApplyAdapter) Restore(_ context.Context, _, _ json.RawMessage) error {
	return errors.New("wifi: restore without captured evidence is refused; local recovery required")
}

// RestoreCaptured replays the inverse from the journaled evidence:
// previous configuration bytes (or removal) and previous unit state.
func (a *wifiApplyAdapter) RestoreCaptured(ctx context.Context, _ /*before*/, _ /*candidate*/ json.RawMessage, recovery json.RawMessage) error {
	if a.control.Service == nil {
		return errors.New("wifi: privileged hostapd boundary is not wired on this host")
	}
	var ev wifiHostEvidence
	if err := json.Unmarshal(recovery, &ev); err != nil {
		return fmt.Errorf("wifi: recovery evidence is unreadable: %w", err)
	}
	if err := a.control.Service.RestoreConfig(ev.Config, ev.Existed); err != nil {
		return fmt.Errorf("wifi: configuration restore failed: %w", err)
	}
	snap, err := a.control.Service.Observe(ctx)
	if err != nil {
		return fmt.Errorf("wifi: unit observation failed during restore: %w", err)
	}
	if ev.UnitActive != snap.Active {
		if _, err := a.control.Service.SetActive(ctx, ev.UnitActive); err != nil {
			return fmt.Errorf("wifi: unit state restore to active=%v failed: %w", ev.UnitActive, err)
		}
	}
	return nil
}

// WifiApplyService is the journal-first radio manager served over
// IPC. The service of record is the durable journal in the agent
// state directory; the wifi-topology.json plan file stays the draft
// the operator edits.
type WifiApplyService struct {
	mu         sync.Mutex
	closed     bool
	controller *safeapply.Controller
	worker     *safeapply.Worker
	control    *WifiControlHost
	Access     UPnPAccess
}

// NewWifiApplyService opens the durable journal (creating the store
// with an empty plan on first boot) and wires the worker. Crash
// recovery of an interrupted transaction is the controller's startup
// behaviour: a pending transaction replays its captured rollback
// before the service admits new work.
func NewWifiApplyService(storeDir string, control *WifiControlHost, acc UPnPAccess) (*WifiApplyService, error) {
	if control == nil {
		return nil, errors.New("wifi: apply service requires the radio control host")
	}
	if err := os.MkdirAll(storeDir, 0o700); err != nil {
		return nil, fmt.Errorf("wifi: store dir: %w", err)
	}
	validate := func(raw json.RawMessage) error {
		_, err := wifi.ParseTopology(raw)
		return err
	}
	var store *state.Store
	var err error
	// The store path IS the private journal directory; first boot
	// creates it and its empty baseline, every later boot opens the
	// existing journal or fails closed.
	if _, statErr := os.Stat(filepath.Join(storeDir, "state.json")); statErr == nil {
		store, err = state.OpenExisting(storeDir, validate)
	} else {
		empty, _ := wifi.EncodeTopology(wifi.Topology{SchemaVersion: wifi.SchemaVersion})
		store, err = state.Open(storeDir, empty, validate)
	}
	if err != nil {
		return nil, fmt.Errorf("wifi: open store: %w", err)
	}
	adapter := &wifiApplyAdapter{control: control}
	controller, err := safeapply.Open(store, adapter)
	if err != nil {
		_ = store.Close()
		return nil, fmt.Errorf("wifi: open controller: %w", err)
	}
	log.Print("wifi: journal-first safe apply is armed; radio changes require operator confirmation")
	return &WifiApplyService{
		controller: controller,
		worker:     safeapply.NewWorker(controller),
		control:    control,
		Access:     acc,
	}, nil
}

// Close stops the worker/controller (agent shutdown path): an
// unconfirmed transaction is rolled back before shutdown, so a
// service restart never silently confirms a radio change.
func (s *WifiApplyService) Close() {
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

// Apply admits the current draft plan as a transaction and returns
// the worker job. The draft is re-loaded from the plan file so the
// journal always receives the exact bytes the operator saved.
func (s *WifiApplyService) Apply(ctx context.Context, actor, reason string) (safeapply.Job, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return safeapply.Job{}, errors.New("wifi: apply service is closed")
	}
	top, err := s.control.LoadTopology()
	if err != nil {
		return safeapply.Job{}, fmt.Errorf("wifi: draft plan is unreadable: %w", err)
	}
	candidate, err := wifi.EncodeTopology(top)
	if err != nil {
		return safeapply.Job{}, fmt.Errorf("wifi: candidate encode failed: %w", err)
	}
	current, revision, err := s.currentDoc()
	if err != nil {
		return safeapply.Job{}, err
	}
	if string(current) == string(candidate) {
		return safeapply.Job{}, ErrWifiNoChange
	}
	return s.worker.SubmitRequest(revision, "", candidate, actor, reason, WifiConfirmWindow)
}

// Confirm commits the pending transaction after a fresh Verify.
func (s *WifiApplyService) Confirm(transactionID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errors.New("wifi: apply service is closed")
	}
	return s.controller.Confirm(transactionID)
}

// Rollback rolls the pending transaction back to the captured
// before-state.
func (s *WifiApplyService) Rollback(transactionID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errors.New("wifi: apply service is closed")
	}
	return s.controller.Rollback(transactionID)
}

// currentDoc returns the journaled current plan and its revision id.
func (s *WifiApplyService) currentDoc() (json.RawMessage, string, error) {
	snap, err := s.controller.Status()
	if err != nil {
		return nil, "", err
	}
	return snap.Current.Config, snap.Current.ID, nil
}

// Transaction returns the bounded operator view of the pending
// transaction, nil when no transaction is in flight.
func (s *WifiApplyService) Transaction() (*wifi.TransactionState, int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, 0, errors.New("wifi: apply service is closed")
	}
	job, _, err := s.worker.Status()
	if err != nil {
		return nil, 0, err
	}
	if job.TransactionID == "" {
		// Admission progress without a transaction id yet: the
		// preflight round is in flight or refused. Terminal phases
		// are history, not pending work.
		switch job.Phase {
		case "preflight", "failed":
			return &wifi.TransactionState{Phase: job.Phase}, int(WifiConfirmWindow.Seconds()), nil
		}
		return nil, int(WifiConfirmWindow.Seconds()), nil
	}
	switch job.Phase {
	case "committed", "rolled-back":
		return nil, int(WifiConfirmWindow.Seconds()), nil
	}
	return &wifi.TransactionState{ID: job.TransactionID, Phase: job.Phase}, int(WifiConfirmWindow.Seconds()), nil
}

// StartupReconcile converges the runtime to the journaled plan after
// boot. It is best-effort and idempotent: failures land in the radio
// status and never block the agent. The reconcile runs the same gated
// convergence an operator apply runs, minus the journal transition —
// the journaled current is by definition the confirmed state.
func (s *WifiApplyService) StartupReconcile(ctx context.Context) error {
	current, _, err := s.currentDoc()
	if err != nil {
		return err
	}
	top, err := wifi.ParseTopology(current)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrWifiJournalCorrupt, err)
	}
	_, _, err = s.control.applyTopology(ctx, top)
	return err
}

// ensure compile-time contract: the adapter must satisfy both halves
// of the snapshot-capable adapter surface.
var (
	_ safeapply.Adapter         = (*wifiApplyAdapter)(nil)
	_ safeapply.SnapshotAdapter = (*wifiApplyAdapter)(nil)
)
