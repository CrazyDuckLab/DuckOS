// agent/cellular_ipc.go: the cellular control IPC surface.
//
//	GET  /agent/v1/cellular          — status (Observe)
//	PUT  /agent/v1/cellular/plan     — persist the profile plan (ConfigureNetwork)
//	POST /agent/v1/cellular/connect  — activate a profile (ConfigureNetwork)
//	POST /agent/v1/cellular/disconnect — tear the bearer down (ConfigureNetwork)
//	POST /agent/v1/cellular/sim/pin  — SIM PIN unlock, secret in body only
//	POST /agent/v1/cellular/sim/puk  — SIM PUK unlock, secrets in body only
package agent

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/cellular"
	"github.com/CrazyDuckLab/DuckOS/internal/identity"
	"github.com/CrazyDuckLab/DuckOS/internal/state"
)

// CellularPlanMaxBytes bounds the plan upload.
const CellularPlanMaxBytes = cellular.MaxProfilesFile

// ServeCellular dispatches the cellular surface.
func (h *Handler) ServeCellular(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	host, ok := h.modemHost.(*ModemControl)
	if !ok || host == nil {
		problem(w, 503, "cellular_unavailable")
		return
	}
	switch r.URL.EscapedPath() {
	case CellularPath:
		if r.Method != http.MethodGet || r.ContentLength != 0 || r.URL.RawQuery != "" {
			w.Header().Set("Allow", "GET")
			problem(w, 405, "method_not_allowed")
			return
		}
		if !h.authorizeCellular(w, r, identity.Observe) {
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), CellularStatusTimeout)
		defer cancel()
		st, err := host.Status(ctx)
		if err != nil {
			problem(w, 503, "cellular_limit")
			return
		}
		_, editErr := h.modemAccess.Authorize(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), identity.ConfigureNetwork)
		st.PlanEditable = editErr == nil
		if h.cellularApply != nil {
			if tx, window, txErr := h.cellularApply.Transaction(); txErr == nil {
				st.Transaction = tx
				st.ConfirmWindow = window
			}
			if intent, intentErr := h.cellularApply.DesiredIntent(); intentErr == nil {
				st.Desired = intent.Desired
			}
			// The journal-first service owns production mutations:
			// the operator surface is armed through transactions, the
			// legacy inline gate stays closed.
			st.ControlAvailable = true
			st.ControlReason = ""
		}
		writeJSONAgent(w, 200, st)
	case CellularPath + "/plan":
		if r.Method == http.MethodGet {
			if !h.authorizeCellular(w, r, identity.Observe) {
				return
			}
			if r.ContentLength != 0 || r.URL.RawQuery != "" {
				problem(w, 400, "invalid_request")
				return
			}
			plan, err := cellular.LoadPlan(host.Dir)
			if errors.Is(err, os.ErrNotExist) {
				plan = cellular.Plan{SchemaVersion: cellular.SchemaVersion, Profiles: []cellular.Profile{}}
			} else if err != nil {
				problem(w, 503, "cellular_state_unavailable")
				return
			}
			writeJSONAgent(w, 200, plan)
			return
		}
		if r.Method != http.MethodPut {
			w.Header().Set("Allow", "PUT")
			problem(w, 405, "method_not_allowed")
			return
		}
		if r.ContentLength <= 0 || r.ContentLength > CellularPlanMaxBytes {
			problem(w, 400, "invalid_request")
			return
		}
		if !h.authorizeCellular(w, r, identity.ConfigureNetwork) {
			return
		}
		raw, err := io.ReadAll(io.LimitReader(r.Body, CellularPlanMaxBytes+1))
		if err != nil || len(raw) > CellularPlanMaxBytes {
			problem(w, 400, "invalid_request")
			return
		}
		plan, err := cellular.Parse(raw)
		if err != nil {
			problem(w, 422, "cellular_invalid_plan")
			return
		}
		if err := cellular.SavePlan(host.Dir, plan); err != nil {
			problem(w, 503, "cellular_persist_failed")
			return
		}
		writeJSONAgent(w, 200, map[string]any{"status": "ok", "profiles": len(plan.Profiles), "active": plan.ActiveProfile})
	case CellularPath + "/connect":
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			problem(w, 405, "method_not_allowed")
			return
		}
		if !h.authorizeCellular(w, r, identity.ConfigureNetwork) {
			return
		}
		var body struct {
			Profile string `json:"profile"`
		}
		if r.ContentLength > 0 {
			raw, err := io.ReadAll(io.LimitReader(r.Body, 4<<10))
			if err != nil || json.Unmarshal(raw, &body) != nil {
				problem(w, 400, "invalid_request")
				return
			}
		}
		if h.cellularApply != nil {
			intent := cellular.Intent{SchemaVersion: cellular.SchemaVersion, Desired: cellular.IntentConnected, Profile: body.Profile}
			job, err := h.cellularApply.Apply(r.Context(), intent, "api:"+r.RemoteAddr, "cellular connect")
			if errors.Is(err, ErrCellularNoChange) {
				writeJSONAgent(w, 200, map[string]any{"status": "no-change", "reason": "the committed intent already connects this profile"})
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
				"confirmWindow": int(CellularConfirmWindow.Seconds()),
				"note":          "bearer runs the candidate and rolls back automatically unless confirmed within the window",
			})
			return
		}
		if host.RequireSafeApply {
			problem(w, 501, "cellular_safe_apply_required")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), CellularConnectTimeout+CellularStatusTimeout)
		defer cancel()
		st, err := host.Connect(ctx, body.Profile)
		if err != nil {
			writeJSONAgent(w, 503, map[string]any{"status": "connect-failed", "reason": err.Error(), "cellularStatus": st})
			return
		}
		writeJSONAgent(w, 200, st)
	case CellularPath + "/disconnect":
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			problem(w, 405, "method_not_allowed")
			return
		}
		if r.ContentLength != 0 {
			problem(w, 400, "invalid_request")
			return
		}
		if !h.authorizeCellular(w, r, identity.ConfigureNetwork) {
			return
		}
		if h.cellularApply != nil {
			intent := cellular.Intent{SchemaVersion: cellular.SchemaVersion, Desired: cellular.IntentDisconnected}
			job, err := h.cellularApply.Apply(r.Context(), intent, "api:"+r.RemoteAddr, "cellular disconnect")
			if errors.Is(err, ErrCellularNoChange) {
				writeJSONAgent(w, 200, map[string]any{"status": "no-change", "reason": "the committed intent already keeps the bearer disconnected"})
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
				"confirmWindow": int(CellularConfirmWindow.Seconds()),
				"note":          "disconnect stays durable after the operator confirms; rollback restores the bearer",
			})
			return
		}
		if host.RequireSafeApply {
			problem(w, 501, "cellular_safe_apply_required")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), CellularConnectTimeout+CellularStatusTimeout)
		defer cancel()
		st, err := host.Disconnect(ctx)
		if err != nil {
			writeJSONAgent(w, 503, map[string]any{"status": "disconnect-failed", "reason": err.Error()})
			return
		}
		writeJSONAgent(w, 200, st)
	case CellularPath + "/confirm":
		h.serveCellularTx(w, r, true)
	case CellularPath + "/rollback":
		h.serveCellularTx(w, r, false)
	case CellularPath + "/sim/pin":
		h.serveSIMUnlock(w, r, false)
	case CellularPath + "/sim/puk":
		h.serveSIMUnlock(w, r, true)
	default:
		problem(w, 404, "unknown_operation")
	}
}

// serveSIMUnlock dispatches the SIM PIN/PUK unlock actions. Secrets
// arrive in the request body, go straight to the D-Bus transport and
// are never echoed into responses, logs, or problem documents — the
// error surface is the transport's own static secret-free reason.
func (h *Handler) serveSIMUnlock(w http.ResponseWriter, r *http.Request, puk bool) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	host, ok := h.modemHost.(*ModemControl)
	if !ok || host == nil {
		problem(w, 503, "cellular_unavailable")
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		problem(w, 405, "method_not_allowed")
		return
	}
	if r.ContentLength <= 0 || r.ContentLength > 4<<10 {
		problem(w, 400, "invalid_request")
		return
	}
	if !h.authorizeCellular(w, r, identity.ConfigureNetwork) {
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 4<<10))
	if err != nil || json.Unmarshal(raw, &struct{}{}) != nil {
		problem(w, 400, "invalid_request")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), CellularStatusTimeout+8*time.Second)
	defer cancel()
	if puk {
		var body struct {
			PUK    string `json:"puk"`
			NewPIN string `json:"newPin"`
		}
		if json.Unmarshal(raw, &body) != nil {
			problem(w, 422, "cellular_invalid_unlock")
			return
		}
		err = host.UnlockPUK(ctx, body.PUK, body.NewPIN)
	} else {
		var body struct {
			PIN string `json:"pin"`
		}
		if json.Unmarshal(raw, &body) != nil {
			problem(w, 422, "cellular_invalid_unlock")
			return
		}
		err = host.UnlockPIN(ctx, body.PIN)
	}
	if err != nil {
		// The reason is the transport's static, secret-free text.
		writeJSONAgent(w, 422, map[string]any{"status": "unlock-refused", "reason": err.Error()})
		return
	}
	writeJSONAgent(w, 200, map[string]any{"status": "unlock-accepted"})
}

// serveCellularTx confirms or rolls back the pending intent
// transaction.
func (h *Handler) serveCellularTx(w http.ResponseWriter, r *http.Request, confirm bool) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		problem(w, 405, "method_not_allowed")
		return
	}
	if r.URL.RawQuery != "" {
		problem(w, 400, "invalid_request")
		return
	}
	if !h.authorizeCellular(w, r, identity.ConfigureNetwork) {
		return
	}
	if h.cellularApply == nil {
		problem(w, 501, "cellular_safe_apply_required")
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
		dec := json.NewDecoder(strings.NewReader(string(raw)))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&body); err != nil || !state.ValidTransactionID(body.TransactionID) {
			problem(w, 400, "invalid_request")
			return
		}
	}
	job, _, err := h.cellularApply.worker.Status()
	if err != nil || job.TransactionID == "" || (body.TransactionID != "" && job.TransactionID != body.TransactionID) {
		writeJSONAgent(w, 409, map[string]any{"status": "transaction-conflict", "reason": "no matching pending cellular transaction"})
		return
	}
	if confirm {
		err = h.cellularApply.Confirm(job.TransactionID)
	} else {
		err = h.cellularApply.Rollback(job.TransactionID)
	}
	if err != nil {
		writeJSONAgent(w, 409, map[string]any{"status": "transaction-conflict", "reason": err.Error()})
		return
	}
	writeJSONAgent(w, 200, map[string]any{"status": "ok"})
}

func (h *Handler) authorizeCellular(w http.ResponseWriter, r *http.Request, perm identity.Permission) bool {
	if h.modemAccess == nil {
		problem(w, 503, "cellular_unauthorized_surface")
		return false
	}
	v := r.Header.Get("Authorization")
	if len(v) < 7 || v[:7] != "Bearer " {
		problem(w, 401, "unauthorized")
		return false
	}
	if _, err := h.modemAccess.Authorize(v[7:], perm); err != nil {
		problem(w, 403, "forbidden")
		return false
	}
	return true
}

// EnableModemControl registers the cellular control host. The host
// replaces the read-only inventory host: /agent/v1/modems keeps its
// observation contract, the control surface is served here.
func (h *Handler) EnableModemControl(host *ModemControl, access UPnPAccess) {
	h.modemHost = host
	h.modemAccess = access
}

// EnableCellularApply registers the journal-first intent service.
// When present, connect/disconnect admit transactions and the
// reconciler converges to the committed intent.
func (h *Handler) EnableCellularApply(service *CellularApplyService) {
	h.cellularApply = service
}
