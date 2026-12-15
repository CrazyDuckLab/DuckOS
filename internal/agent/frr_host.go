// agent/frr_host.go: the FRR IPC surface. Every configuration change
// flows through the transactional Safe Apply controller (typed
// validation, vtysh -C preflight, durable journal + before-state
// snapshot, privilege-separated apply, runtime readback, management
// routing protection, operator confirmation, automatic timeout
// rollback, crash recovery) — a working routing configuration is
// never replaced without an enforceable recovery transaction.
package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/frr"
	"github.com/CrazyDuckLab/DuckOS/internal/identity"
	"github.com/CrazyDuckLab/DuckOS/internal/safeapply"
	"github.com/CrazyDuckLab/DuckOS/internal/state"
)

// FRR confirm window: the operator confirms within this bound; the
// safeapply watchdog auto-rolls back on expiry (2–15 min enforced by
// the controller).
const frrConfirmWindow = 5 * time.Minute

// FRRHost wraps the real *frr.Runtime and its transactional Safe
// Apply controller so the IPC layer never has to know about FRR
// internals.
type FRRHost struct {
	runtime *frr.Runtime
	// Access re-authorizes every request at the agent boundary. The
	// public API already gates /api/v1/frr behind the operator's
	// bearer token; this second gate pins the forwarded identity to
	// Observe (status) or ConfigureNetwork (apply/confirm/rollback)
	// even for direct agent-socket callers.
	Access UPnPAccess
	// tx is the transactional Safe Apply controller. Nil keeps the
	// surface fail-closed: apply/confirm/rollback answer 503.
	tx *safeapply.Controller
}

// NewFRRHost returns the host bound to the production runtime. A nil
// runtime returns nil — callers MUST refuse to register a nil host so
// the IPC layer never invents availability.
func NewFRRHost(rt *frr.Runtime, access UPnPAccess) *FRRHost {
	if rt == nil {
		return nil
	}
	return &FRRHost{runtime: rt, Access: access}
}

// OpenFRRTransaction opens the durable transaction journal and the
// safeapply controller for the runtime. stateDir is the FRR manager
// state directory; the journal lives in <stateDir>/transactions. The
// journal's current document mirrors the manager's live configuration
// so every rollback target is the real previous state.
func OpenFRRTransaction(rt *frr.Runtime, stateDir string) (*safeapply.Controller, error) {
	if rt == nil {
		return nil, errors.New("frr: runtime is required for the transaction journal")
	}
	txDir := stateDir + "/transactions"
	// The transaction journal directory is created here, not by
	// state.Open: state.Open refuses a missing directory (ENOENT) and
	// the audit witness showed the fresh-install outcome "no catalog of
	// transactions" on BOTH guests — the FRR surface stayed disabled on
	// every new install. The dir is private (0700, root) matching the
	// other Agent-owned journals; the agent runs as root and owns the
	// parent state dir, so this mkdir cannot drift (and is re-asserted
	// at every agent start/reboot).
	if err := os.MkdirAll(txDir, 0o700); err != nil {
		return nil, fmt.Errorf("frr: transaction directory %s: %w", txDir, err)
	}
	validate := func(b json.RawMessage) error {
		var cfg frr.Config
		if err := json.Unmarshal(b, &cfg); err != nil {
			return err
		}
		return cfg.Valid()
	}
	initial := frr.Config{Daemons: []frr.Daemon{frr.DaemonZebra, frr.DaemonBGP}}
	if cfg := rt.ManagerConfig(); len(cfg.Daemons) > 0 {
		initial = cfg
	}
	initialJSON, err := json.Marshal(initial)
	if err != nil {
		return nil, err
	}
	store, err := state.Open(txDir, initialJSON, validate)
	if err != nil {
		return nil, fmt.Errorf("frr: transaction journal: %w", err)
	}
	adapter := frr.NewSafeApplyAdapter(rt)
	controller, err := safeapply.Open(store, adapter)
	if err != nil {
		_ = store.Close()
		return nil, fmt.Errorf("frr: transaction controller: %w", err)
	}
	return controller, nil
}

// SetTransaction wires the controller (production wiring). A nil
// controller keeps the mutation surface fail-closed.
func (h *FRRHost) SetTransaction(tx *safeapply.Controller) {
	h.tx = tx
}

func (h *FRRHost) Close() {
	if h != nil && h.tx != nil {
		h.tx.Close()
	}
	if h != nil && h.runtime != nil {
		h.runtime.Stop()
	}
}

// authorizeFRR enforces the per-request permission and returns the
// authenticated operator (used as the transaction actor). Nil Access
// keeps the surface fail-closed (503), matching the other privileged
// hosts.
func (h *FRRHost) authorizeFRR(w http.ResponseWriter, r *http.Request, perm identity.Permission) (identity.User, bool) {
	if h.Access == nil {
		writeFRRProblem(w, 503, "frr_unauthorized_surface", "FRR surface has no authorizer wired.")
		return identity.User{}, false
	}
	v := r.Header.Get("Authorization")
	if len(v) < 7 || v[:7] != "Bearer " {
		writeFRRProblem(w, 401, "unauthorized", "FRR requests require a bearer token.")
		return identity.User{}, false
	}
	user, err := h.Access.Authorize(v[7:], perm)
	if err != nil {
		writeFRRProblem(w, 403, "forbidden", "The role does not permit this FRR operation.")
		return identity.User{}, false
	}
	if user.Username == "" {
		user.Username = "operator"
	}
	return user, true
}

// ServeFRR routes GET /agent/v1/frr to Status + transaction snapshot,
// the sub-paths to the transactional Apply / Confirm / Rollback. The
// handler enforces the canonical HTTP contract; the safeapply
// controller owns the FRR lifecycle.
func (h *FRRHost) ServeFRR(w http.ResponseWriter, r *http.Request) {
	if h == nil || h.runtime == nil {
		writeFRRProblem(w, 503, "frr_unavailable", "FRR runtime is not configured.")
		return
	}
	switch r.URL.EscapedPath() {
	case frr.FRRPath:
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", "GET")
			writeFRRProblem(w, 405, "method_not_allowed", "FRR status accepts GET only.")
			return
		}
		if _, ok := h.authorizeFRR(w, r, identity.Observe); !ok {
			return
		}
		status, err := h.runtime.MarshalStatus("")
		if err != nil {
			writeFRRProblem(w, 503, "encode_failed", "Could not encode FRR status.")
			return
		}
		writeFRRJSON(w, 200, h.withTransaction(status))
		return
	case frr.FRRApplyPath:
		h.serveApply(w, r)
		return
	case frr.FRRConfirmPath:
		h.serveConfirm(w, r)
		return
	case frr.FRRRollbackPath:
		h.serveRollback(w, r)
		return
	}
	writeFRRProblem(w, 404, "not_found", "Unknown FRR operation.")
}

// withTransaction merges the transaction snapshot into the status
// document (additive field; existing consumers keep working).
func (h *FRRHost) withTransaction(status []byte) []byte {
	doc := map[string]json.RawMessage{"status": json.RawMessage(status)}
	if h.tx == nil {
		doc["transaction"] = json.RawMessage(`{"wired":false,"reason":"transactional controller is not wired; apply is refused"}`)
		out, err := json.Marshal(doc)
		if err != nil {
			return status
		}
		return out
	}
	snap, err := h.tx.Status()
	if err != nil {
		doc["transaction"] = json.RawMessage(`{"wired":true,"recoveryRequired":true}`)
	} else {
		// The authoritative outcome tail rides the transaction blob
		// (additive field; bounded — the journal keeps 32, the page
		// correlates the pending it knew against the last 8). When the
		// pending disappears, its OUTCOME — confirmed, rolled back by
		// another operator or by the expiry handler — is the only
		// server-proven story; the bare disappearance is not (live
		// witness: outputs/codex-handoff-bdfbf9a-reaccept REPORT
		// finding 1 — the page claimed auto-rollback for a pending
		// another operator had confirmed).
		outcomes := snap.Outcomes
		if len(outcomes) > 8 {
			outcomes = outcomes[:8]
		}
		tail := make([]map[string]any, 0, len(outcomes))
		for _, o := range outcomes {
			tail = append(tail, map[string]any{
				"id":          o.TransactionID,
				"result":      o.Result,
				"completedAt": o.CompletedAt,
			})
		}
		txBlob, _ := json.Marshal(map[string]any{
			"wired":        true,
			"pending":      snap.Pending != nil,
			"currentID":    snap.Current.ID,
			"pendingID":    pendingID(snap.Pending),
			"pendingPhase": pendingPhase(snap.Pending),
			"deadline":     pendingDeadline(snap.Pending),
			"history":      len(snap.History),
			"outcomes":     tail,
		})
		doc["transaction"] = json.RawMessage(txBlob)
		// The authoritative current config rides the status document
		// (additive field). The dashboard's peer editor merges its
		// single-resource edit into THIS config before the apply —
		// the apply channel serializes the body as a full candidate,
		// so a form-only body would drop every other configured
		// neighbor (independent witness: bgp-edit-preserve, REPORT
		// finding 4). Never marshaled from defaults: an empty config
		// means the field is absent, and the editor refuses the edit.
		// The read surface is PUBLIC (Observe): secrets are scrubbed
		// here with an EXPLICIT field policy — the neighbor password
		// (TCP MD5) and the BGP peer secret live server-side in the
		// journal and never leave it through a read (independent
		// witness: REPORT finding 3 — the status returned the stored
		// configuration verbatim, DTO supports the password field).
		if len(snap.Current.Config) > 0 && json.Valid(snap.Current.Config) {
			doc["config"] = json.RawMessage(scrubFRRSecrets(snap.Current.Config))
		}
	}
	out, err := json.Marshal(doc)
	if err != nil {
		return status
	}
	return out
}

func pendingID(p *state.Transaction) string {
	if p == nil {
		return ""
	}
	return p.ID
}

func pendingPhase(p *state.Transaction) string {
	if p == nil {
		return ""
	}
	return string(p.Phase)
}

func pendingDeadline(p *state.Transaction) time.Time {
	if p == nil {
		return time.Time{}
	}
	return p.Deadline
}

// serveApply runs the transactional apply: typed validation +
// rendering + vtysh -C preflight + snapshot happen inside the
// controller; the response is an awaiting-confirmation transaction
// the operator must confirm before the window closes.
func (h *FRRHost) serveApply(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeFRRProblem(w, 405, "method_not_allowed", "FRR apply accepts POST only.")
		return
	}
	user, ok := h.authorizeFRR(w, r, identity.ConfigureNetwork)
	if !ok {
		return
	}
	if h.tx == nil {
		writeFRRProblem(w, 503, "frr_unavailable", "FRR transactional controller is not wired; apply is refused.")
		return
	}
	if r.ContentLength > frr.ApplyMaxBytes {
		writeFRRProblem(w, 413, "payload_too_large", "FRR config exceeds the Agent cap.")
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, frr.ApplyMaxBytes+1))
	if err != nil {
		writeFRRProblem(w, 400, "invalid_request", "Could not read FRR config.")
		return
	}
	if len(body) > frr.ApplyMaxBytes {
		writeFRRProblem(w, 413, "payload_too_large", "FRR config exceeds the Agent cap.")
		return
	}
	var cfg frr.Config
	if err := json.Unmarshal(body, &cfg); err != nil {
		writeFRRProblem(w, 400, "invalid_request", "FRR config is not canonical JSON.")
		return
	}
	// The dashboard reads the SCRUBBED status (no secrets), so its
	// candidate carries neighbors without the password. The stored
	// journal is the secret authority: hidden attributes (the neighbor
	// TCP-MD5 password) are restored server-side for neighbors the
	// candidate still addresses — the editor's merge never sees the
	// secret and an omission must not strip it (independent witness:
	// REPORT finding 3 — "сохранение скрытых атрибутов при правках
	// обеспечь на сервере").
	if snapNow, err := h.tx.Status(); err == nil && len(snapNow.Current.Config) > 0 {
		var stored frr.Config
		if err := json.Unmarshal(snapNow.Current.Config, &stored); err == nil {
			restoreNeighborSecrets(&cfg, &stored)
		}
	}
	var reqBody struct {
		Reason string `json:"reason"`
	}
	_ = json.Unmarshal(body, &reqBody)
	reason := reqBody.Reason
	if reason == "" {
		reason = "frr apply via API"
	}
	candidate, err := json.Marshal(cfg)
	if err != nil {
		writeFRRProblem(w, 400, "invalid_request", "FRR config is not canonical JSON.")
		return
	}
	snap, err := h.tx.Status()
	if err != nil {
		writeFRRProblem(w, 503, "frr_transaction_recovery", "FRR transaction journal is in recovery; apply refused.")
		return
	}
	if snap.Pending != nil {
		writeFRRJSON(w, 409, mustEncode(map[string]any{
			"version":   1,
			"result":    "pending-transaction",
			"reason":    "confirm or roll back the pending transaction first",
			"pendingID": snap.Pending.ID,
			"deadline":  snap.Pending.Deadline,
		}))
		return
	}
	tx, err := h.tx.Apply(snap.Current.ID, candidate, user.Username, reason, frrConfirmWindow)
	if err != nil {
		if errors.Is(err, state.ErrConflict) {
			writeFRRJSON(w, 409, mustEncode(map[string]any{"version": 1, "result": "conflict", "reason": err.Error()}))
			return
		}
		writeFRRProblem(w, 422, "apply_refused", err.Error())
		return
	}
	writeFRRJSON(w, 200, mustEncode(map[string]any{
		"version":     1,
		"result":      "awaiting-confirmation",
		"transaction": map[string]any{"id": tx.ID, "deadline": tx.Deadline, "phase": string(tx.Phase)},
		"confirmPath": frr.FRRConfirmPath,
		"reason":      reason,
	}))
}

// serveConfirm commits the pending transaction inside its window; an
// expired window has already auto-rolled back (the controller answers
// honestly either way).
func (h *FRRHost) serveConfirm(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeFRRProblem(w, 405, "method_not_allowed", "FRR confirm accepts POST only.")
		return
	}
	if _, ok := h.authorizeFRR(w, r, identity.ConfigureNetwork); !ok {
		return
	}
	if h.tx == nil {
		writeFRRProblem(w, 503, "frr_unavailable", "FRR transactional controller is not wired.")
		return
	}
	var body struct {
		ID string `json:"id"`
	}
	raw, _ := io.ReadAll(io.LimitReader(r.Body, 1<<16))
	if err := json.Unmarshal(raw, &body); err != nil || body.ID == "" {
		writeFRRProblem(w, 400, "invalid_request", "FRR confirm requires the transaction id.")
		return
	}
	if err := h.tx.Confirm(body.ID); err != nil {
		if errors.Is(err, state.ErrConflict) {
			writeFRRJSON(w, 409, mustEncode(map[string]any{"version": 1, "result": "conflict", "reason": err.Error()}))
			return
		}
		writeFRRJSON(w, 422, mustEncode(map[string]any{"version": 1, "result": "confirm-refused", "reason": err.Error()}))
		return
	}
	data, _ := h.runtime.MarshalLifecycle("confirmed", "")
	writeFRRJSON(w, 200, data)
}

// serveRollback aborts the pending transaction (restoring the
// previous configuration through the controller). Rolling back a
// committed configuration is a new transaction whose candidate is the
// manager's previous document — it runs through the same recovery
// machinery instead of a direct mutation.
func (h *FRRHost) serveRollback(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeFRRProblem(w, 405, "method_not_allowed", "FRR rollback accepts POST only.")
		return
	}
	user, ok := h.authorizeFRR(w, r, identity.ConfigureNetwork)
	if !ok {
		return
	}
	if h.tx == nil {
		writeFRRProblem(w, 503, "frr_unavailable", "FRR transactional controller is not wired; rollback is refused.")
		return
	}
	var body struct {
		Reason string `json:"reason"`
		ID     string `json:"id"`
	}
	raw, _ := io.ReadAll(io.LimitReader(r.Body, 1<<16))
	_ = json.Unmarshal(raw, &body)
	snap, err := h.tx.Status()
	if err != nil {
		writeFRRProblem(w, 503, "frr_transaction_recovery", "FRR transaction journal is in recovery; rollback refused.")
		return
	}
	if snap.Pending != nil {
		id := body.ID
		if id == "" || id == snap.Pending.ID {
			if err := h.tx.Rollback(snap.Pending.ID); err != nil {
				writeFRRJSON(w, 422, mustEncode(map[string]any{"version": 1, "result": "rollback-failed", "reason": err.Error()}))
				return
			}
			data, _ := h.runtime.MarshalLifecycle("rolled-back", body.Reason)
			writeFRRJSON(w, 200, data)
			return
		}
	}
	// No pending transaction: roll the committed configuration back to
	// the previous one as a full transaction.
	prev := h.runtime.ManagerPreviousConfig()
	if len(prev.Daemons) == 0 {
		writeFRRJSON(w, 422, mustEncode(map[string]any{
			"version": 1,
			"result":  "rollback-refused",
			"reason":  "no previous configuration is recorded to roll back to",
		}))
		return
	}
	candidate, err := json.Marshal(prev)
	if err != nil {
		writeFRRProblem(w, 500, "encode_failed", "Could not encode the previous configuration.")
		return
	}
	reason := body.Reason
	if reason == "" {
		reason = "operator rollback to previous configuration"
	}
	tx, err := h.tx.Apply(snap.Current.ID, candidate, user.Username, reason, frrConfirmWindow)
	if err != nil {
		writeFRRProblem(w, 422, "rollback_refused", err.Error())
		return
	}
	writeFRRJSON(w, 200, mustEncode(map[string]any{
		"version":     1,
		"result":      "awaiting-confirmation",
		"transaction": map[string]any{"id": tx.ID, "deadline": tx.Deadline, "phase": string(tx.Phase)},
		"confirmPath": frr.FRRConfirmPath,
		"reason":      reason,
	}))
}

func mustEncode(v any) []byte {
	data, err := json.Marshal(v)
	if err != nil {
		return []byte(`{"version":1,"code":"encode_failed","message":"internal encoding failure"}`)
	}
	return data
}

func writeFRRJSON(w http.ResponseWriter, status int, body []byte) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func writeFRRProblem(w http.ResponseWriter, status int, code, message string) {
	writeFRRJSON(w, status, mustEncode(map[string]any{
		"version":  1,
		"code":     code,
		"category": frrProblemCategory(status),
		"message":  message,
	}))
}

func frrProblemCategory(status int) string {
	switch {
	case status == 400, status == 405, status == 413:
		return "invalid_request"
	case status == 401, status == 403, status == 503:
		return "unauthorized"
	case status == 409, status == 422:
		return "invalid_state"
	case status >= 500:
		return "internal"
	}
	return "internal"
}

// restoreNeighborSecrets copies the stored neighbor secrets into the
// candidate wherever the candidate addresses the same neighbor (same
// section name + address) and omitted the secret (the dashboard never
// receives it). Sections and neighbors the candidate drops are simply
// the operator's withdrawal — the secret dies with the record.
func restoreNeighborSecrets(candidate, stored *frr.Config) {
	for si := range candidate.BGP {
		cand := &candidate.BGP[si]
		for _, storedSession := range stored.BGP {
			if storedSession.Name != cand.Name {
				continue
			}
			for ni := range cand.Neighbors {
				cn := &cand.Neighbors[ni]
				if cn.Password != "" {
					continue
				}
				for _, sn := range storedSession.Neighbors {
					if sn.Address == cn.Address && sn.Password != "" {
						cn.Password = sn.Password
						break
					}
				}
			}
			break
		}
	}
}

// scrubFRRSecrets removes the secret fields from an FRR config document
// intended for the public read surface. The apply channel keeps the
// stored secrets server-side: the editor's merge reads the SCRUBBED
// config, omits the password it never saw, and the apply-side upsert
// preserves the stored secret for neighbors it does not touch — a
// field-presence check, not a values diff.
func scrubFRRSecrets(config json.RawMessage) json.RawMessage {
	var doc any
	if err := json.Unmarshal(config, &doc); err != nil {
		return config
	}
	scrubValue(doc)
	out, err := json.Marshal(doc)
	if err != nil {
		return config
	}
	return out
}

func scrubValue(v any) {
	switch tv := v.(type) {
	case map[string]any:
		for key := range tv {
			if strings.EqualFold(key, "password") {
				delete(tv, key)
				continue
			}
			scrubValue(tv[key])
		}
	case []any:
		for _, item := range tv {
			scrubValue(item)
		}
	}
}
