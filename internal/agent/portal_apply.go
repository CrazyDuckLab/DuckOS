// agent/portal_apply.go: the journal-first captive-portal
// configuration service.
//
//	PUBLIC -> Engine.PortalProxy -> Agent IPC -> PortalApplyService
//	       -> safeapply.Worker -> safeapply.Controller (own durable
//	       journal) -> portalApplyAdapter -> gated PortalHost apply
//
// A production portal configuration change is a transaction over a
// portal.Config candidate: the previous configuration bytes and the
// portal nft table readback are captured as recovery evidence, the
// apply persists and converges the program through the existing
// launcher boundary, and the change stays pending until the operator
// confirms inside the bounded window — otherwise the captured
// configuration is restored and the program re-applied. The legacy
// inline Configure stays blocked (RequireSafeApplyConfiguration);
// the journal service is the only production path.
package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/identity"
	"github.com/CrazyDuckLab/DuckOS/internal/portal"
	"github.com/CrazyDuckLab/DuckOS/internal/safeapply"
	"github.com/CrazyDuckLab/DuckOS/internal/state"
)

// PortalConfirmWindow is the confirmation window for portal
// configuration admissions.
const PortalConfirmWindow = 300 * time.Second

// portalApplyAdapter is the safeapply.Adapter over the portal host.
// The candidate document is a portal.Config JSON.
type portalApplyAdapter struct {
	host *PortalHost
}

func (a *portalApplyAdapter) decode(doc json.RawMessage) (portal.Config, error) {
	var cfg portal.Config
	dec := json.NewDecoder(bytesReader(doc))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		return cfg, err
	}
	return cfg, cfg.Validate()
}

// Preflight validates the candidate without touching the host: model
// validation plus the management-plane guard (a portal must never
// attach to the management LAN).
func (a *portalApplyAdapter) Preflight(ctx context.Context, _ /*current*/, candidate json.RawMessage) error {
	cfg, err := a.decode(candidate)
	if err != nil {
		return err
	}
	if a.host.NetworkGuard != nil {
		if err := a.host.NetworkGuard(ctx, cfg); err != nil {
			return err
		}
	}
	return nil
}

// portalHostEvidence is the durable before-state: the previous
// config.json bytes plus the portal table readback.
type portalHostEvidence struct {
	Config       json.RawMessage `json:"config,omitempty"`
	Existed      bool            `json:"existed"`
	TablePresent bool            `json:"tablePresent"`
}

func (a *portalApplyAdapter) captureTable(ctx context.Context) (bool, error) {
	raw, err := a.host.nft.ListTableJSON("inet", "duckos_portal")
	if err != nil {
		// An absent table is a legitimate before-state: the kernel
		// refuses listing an unknown table, and the launcher
		// surfaces that as "no such file/table".
		msg := err.Error()
		if strings.Contains(msg, "No such file") || strings.Contains(msg, "no such table") || strings.Contains(msg, "no table") {
			return false, nil
		}
		return false, fmt.Errorf("portal: table readback failed: %w", err)
	}
	return strings.Contains(string(raw), "duckos_portal"), nil
}

func (a *portalApplyAdapter) Capture(ctx context.Context, _ /*current*/, _ /*candidate*/ json.RawMessage) (json.RawMessage, error) {
	raw, existed, err := a.host.ReadConfigJSON()
	if err != nil {
		return nil, fmt.Errorf("portal: previous configuration is unreadable: %w", err)
	}
	present, err := a.captureTable(ctx)
	if err != nil {
		return nil, err
	}
	ev := portalHostEvidence{Existed: existed, TablePresent: present}
	if existed {
		ev.Config = raw
	}
	return json.Marshal(ev)
}

// Apply persists and converges the candidate through the gated host.
func (a *portalApplyAdapter) Apply(ctx context.Context, _ /*current*/, candidate json.RawMessage) error {
	cfg, err := a.decode(candidate)
	if err != nil {
		return err
	}
	if err := a.host.ApplyConfiguration(ctx, cfg); err != nil {
		return err
	}
	return nil
}

// Verify proves the committed state: an enabled portal must observe
// its owned table through the launcher; a disabled portal must not
// leave one behind.
func (a *portalApplyAdapter) Verify(ctx context.Context, candidate json.RawMessage) error {
	cfg, err := a.decode(candidate)
	if err != nil {
		return err
	}
	present, err := a.captureTable(ctx)
	if err != nil {
		return fmt.Errorf("portal: verify failed: %w", err)
	}
	if cfg.Enabled && !present {
		return errors.New("portal: verify failed: the portal table is absent after apply")
	}
	if !cfg.Enabled && present {
		return errors.New("portal: verify failed: the portal table is still present after disable")
	}
	return nil
}

// Restore refuses without captured evidence (journal predates RC4).
func (a *portalApplyAdapter) Restore(_ context.Context, _, _ json.RawMessage) error {
	return errors.New("portal: restore without captured evidence is refused; local recovery required")
}

// RestoreCaptured replays the captured configuration and re-applies
// the program so the kernel matches the restored document.
func (a *portalApplyAdapter) RestoreCaptured(ctx context.Context, _ /*before*/, _ /*candidate*/ json.RawMessage, recovery json.RawMessage) error {
	var ev portalHostEvidence
	if err := json.Unmarshal(recovery, &ev); err != nil {
		return fmt.Errorf("portal: recovery evidence is unreadable: %w", err)
	}
	if err := a.host.RestoreConfigJSON(ctx, ev.Config, ev.Existed); err != nil {
		return fmt.Errorf("portal: configuration restore failed: %w", err)
	}
	return nil
}

// PortalApplyService is the journal-first portal configuration
// manager served over IPC.
type PortalApplyService struct {
	mu         sync.Mutex
	closed     bool
	controller *safeapply.Controller
	worker     *safeapply.Worker
	host       *PortalHost
	Access     UPnPAccess
}

// NewPortalApplyService opens the durable journal (creating the
// store with a disabled-portal baseline on first boot) and wires the
// worker. Crash recovery of an interrupted transaction is the
// controller's startup behaviour.
func NewPortalApplyService(storeDir string, host *PortalHost, acc UPnPAccess) (*PortalApplyService, error) {
	if host == nil {
		return nil, errors.New("portal: apply service requires the portal host")
	}
	if err := os.MkdirAll(storeDir, 0o700); err != nil {
		return nil, fmt.Errorf("portal: store dir: %w", err)
	}
	validate := func(raw json.RawMessage) error {
		var cfg portal.Config
		dec := json.NewDecoder(bytesReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&cfg); err != nil {
			return err
		}
		return cfg.Validate()
	}
	baseline, _ := json.Marshal(portal.Config{SchemaVersion: portal.SchemaVersion, Enabled: false, InterfaceID: "lan0", InterfaceName: "lan0", PortalPort: 8085, SessionTTL: "1h", MaxSessions: 64})
	var store *state.Store
	var err error
	if _, statErr := os.Stat(filepath.Join(storeDir, "state.json")); statErr == nil {
		store, err = state.OpenExisting(storeDir, validate)
	} else {
		store, err = state.Open(storeDir, baseline, validate)
	}
	if err != nil {
		return nil, fmt.Errorf("portal: open store: %w", err)
	}
	adapter := &portalApplyAdapter{host: host}
	controller, err := safeapply.Open(store, adapter)
	if err != nil {
		_ = store.Close()
		return nil, fmt.Errorf("portal: open controller: %w", err)
	}
	return &PortalApplyService{
		controller: controller,
		worker:     safeapply.NewWorker(controller),
		host:       host,
		Access:     acc,
	}, nil
}

// Close stops the worker/controller (agent shutdown path): an
// unconfirmed transaction is rolled back before shutdown.
func (s *PortalApplyService) Close() {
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

// ErrPortalNoChange marks a candidate identical to the committed one.
var ErrPortalNoChange = errors.New("portal: the committed configuration already matches the request")

// Apply admits a portal configuration change as a transaction.
func (s *PortalApplyService) Apply(ctx context.Context, candidate json.RawMessage, actor, reason string) (safeapply.Job, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return safeapply.Job{}, errors.New("portal: apply service is closed")
	}
	snap, err := s.controller.Status()
	if err != nil {
		return safeapply.Job{}, err
	}
	if string(snap.Current.Config) == string(candidate) {
		return safeapply.Job{}, ErrPortalNoChange
	}
	return s.worker.SubmitRequest(snap.Current.ID, "", candidate, actor, reason, PortalConfirmWindow)
}

// Confirm commits the pending transaction after a fresh Verify.
func (s *PortalApplyService) Confirm(transactionID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errors.New("portal: apply service is closed")
	}
	return s.controller.Confirm(transactionID)
}

// Rollback restores the captured configuration.
func (s *PortalApplyService) Rollback(transactionID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errors.New("portal: apply service is closed")
	}
	return s.controller.Rollback(transactionID)
}

// Transaction returns the bounded operator view of the pending
// transaction (nil when nothing is pending).
func (s *PortalApplyService) Transaction() (string, string, int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return "", "", 0, errors.New("portal: apply service is closed")
	}
	job, _, err := s.worker.Status()
	if err != nil {
		return "", "", 0, err
	}
	if job.TransactionID == "" {
		switch job.Phase {
		case "preflight", "failed":
			return "", job.Phase, int(PortalConfirmWindow.Seconds()), nil
		}
		return "", "", int(PortalConfirmWindow.Seconds()), nil
	}
	switch job.Phase {
	case "committed", "rolled-back":
		return "", "", int(PortalConfirmWindow.Seconds()), nil
	}
	return job.TransactionID, job.Phase, int(PortalConfirmWindow.Seconds()), nil
}

// ensure compile-time contract.
var (
	_ safeapply.Adapter         = (*portalApplyAdapter)(nil)
	_ safeapply.SnapshotAdapter = (*portalApplyAdapter)(nil)
)

// PortalConfigurePath is the Agent IPC route that admits a portal
// configuration transaction.
const PortalConfigurePath = "/agent/v1/portal/configure"

// ServePortalConfigure handles POST /agent/v1/portal/configure.
func (h *Handler) ServePortalConfigure(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		problem(w, 405, "method_not_allowed")
		return
	}
	if h.portalApply == nil {
		problem(w, 501, "portal_safe_apply_required")
		return
	}
	if r.ContentLength <= 0 || r.ContentLength > 64<<10 {
		problem(w, 400, "invalid_request")
		return
	}
	v := r.Header.Get("Authorization")
	if len(v) < 7 || v[:7] != "Bearer " {
		problem(w, 401, "unauthorized")
		return
	}
	access := h.portalApply.Access
	if access == nil {
		problem(w, 503, "portal_unauthorized_surface")
		return
	}
	if _, err := access.Authorize(v[7:], identity.ConfigureNetwork); err != nil {
		problem(w, 403, "forbidden")
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 64<<10+1))
	if err != nil || len(raw) > 64<<10 {
		problem(w, 400, "invalid_request")
		return
	}
	job, err := h.portalApply.Apply(r.Context(), json.RawMessage(raw), "api:"+r.RemoteAddr, "portal configure")
	if errors.Is(err, ErrPortalNoChange) {
		writeJSONAgent(w, 200, map[string]any{"status": "no-change", "reason": "the committed configuration already matches the request"})
		return
	}
	if err != nil {
		writeJSONAgent(w, 409, map[string]any{"status": "admission-refused", "reason": err.Error()})
		return
	}
	writeJSONAgent(w, http.StatusAccepted, map[string]any{
		"status":        "admitted",
		"transactionId": job.TransactionID,
		"phase":         job.Phase,
		"confirmWindow": int(PortalConfirmWindow.Seconds()),
	})
}

// ServePortalTx handles POST /agent/v1/portal/confirm and /rollback.
func (h *Handler) ServePortalTx(w http.ResponseWriter, r *http.Request, confirm bool) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		problem(w, 405, "method_not_allowed")
		return
	}
	if h.portalApply == nil {
		problem(w, 501, "portal_safe_apply_required")
		return
	}
	v := r.Header.Get("Authorization")
	if len(v) < 7 || v[:7] != "Bearer " {
		problem(w, 401, "unauthorized")
		return
	}
	access := h.portalApply.Access
	if access == nil {
		problem(w, 503, "portal_unauthorized_surface")
		return
	}
	if _, err := access.Authorize(v[7:], identity.ConfigureNetwork); err != nil {
		problem(w, 403, "forbidden")
		return
	}
	defer r.Body.Close()
	var body struct {
		TransactionID string `json:"transactionId"`
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 4096))
	if err != nil || len(raw) >= 4096 {
		problem(w, 400, "invalid_request")
		return
	}
	if len(raw) > 0 {
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&body); err != nil || !state.ValidTransactionID(body.TransactionID) {
			problem(w, 400, "invalid_request")
			return
		}
	}
	txID, phase, _, err := h.portalApply.Transaction()
	if err != nil || txID == "" || (body.TransactionID != "" && txID != body.TransactionID) {
		writeJSONAgent(w, 409, map[string]any{"status": "transaction-conflict", "reason": fmt.Sprintf("no matching pending portal transaction (phase %q)", phase)})
		return
	}
	if confirm {
		err = h.portalApply.Confirm(txID)
	} else {
		err = h.portalApply.Rollback(txID)
	}
	if err != nil {
		writeJSONAgent(w, 409, map[string]any{"status": "transaction-conflict", "reason": err.Error()})
		return
	}
	writeJSONAgent(w, 200, map[string]any{"status": "ok"})
}

// EnablePortalApply registers the journal-first portal configuration
// service.
func (h *Handler) EnablePortalApply(service *PortalApplyService) {
	h.portalApply = service
}
