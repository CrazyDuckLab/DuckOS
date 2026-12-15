// agent/wifi_ipc.go: mutating IPC surface for the Wi-Fi control plane.
//
//	PUT  /agent/v1/wifi/topology — validate + persist the plan
//	POST /agent/v1/wifi/apply    — converge the unit to the plan
//
// Both require operator identity ConfigureNetwork. The GET status
// surface stays in wifi.go (Observe).
package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"

	"github.com/CrazyDuckLab/DuckOS/internal/identity"
	"github.com/CrazyDuckLab/DuckOS/internal/state"
	"github.com/CrazyDuckLab/DuckOS/internal/wifi"
)

// WifiTopologyMaxBytes bounds the plan upload.
const WifiTopologyMaxBytes = wifi.MaxTopologyBytes

// ServeWifiTopology handles PUT /agent/v1/wifi/topology.
func (h *Handler) ServeWifiTopology(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPut {
		w.Header().Set("Allow", "PUT")
		problem(w, 405, "method_not_allowed")
		return
	}
	if r.ContentLength <= 0 || r.ContentLength > WifiTopologyMaxBytes {
		problem(w, 400, "invalid_request")
		return
	}
	if !h.authorizeWifiMutation(w, r) {
		return
	}
	host, ok := h.wifiHost.(*WifiControlHost)
	if !ok || host == nil {
		problem(w, 503, "wifi_unavailable")
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, WifiTopologyMaxBytes+1))
	if err != nil || len(raw) > WifiTopologyMaxBytes {
		problem(w, 400, "invalid_request")
		return
	}
	top, err := wifi.ParseTopology(raw)
	if err != nil {
		problem(w, 422, "wifi_invalid_plan")
		return
	}
	if err := host.SetTopology(top); err != nil {
		if errors.Is(err, wifi.ErrTopologyCorrupt) {
			problem(w, 503, "wifi_state_corrupt")
			return
		}
		problem(w, 503, "wifi_persist_failed")
		return
	}
	writeJSONAgent(w, 200, map[string]any{"status": "ok", "aps": len(top.APs)})
}

// ServeWifiApply handles POST /agent/v1/wifi/apply.
//
// With the journal-first service wired, the draft plan is admitted as
// a transaction (202): the runtime converges to the candidate, the
// change stays pending and rolls back automatically unless the
// operator confirms inside the window. Without the service the
// canonical gate stays honest: 501 wifi_safe_apply_required.
func (h *Handler) ServeWifiApply(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		problem(w, 405, "method_not_allowed")
		return
	}
	if r.ContentLength != 0 || r.URL.RawQuery != "" {
		problem(w, 400, "invalid_request")
		return
	}
	if !h.authorizeWifiMutation(w, r) {
		return
	}
	host, ok := h.wifiHost.(*WifiControlHost)
	if !ok || host == nil {
		problem(w, 503, "wifi_unavailable")
		return
	}
	if h.wifiApply == nil {
		if host.RequireSafeApply {
			problem(w, 501, "wifi_safe_apply_required")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), WifiApplyTimeout)
		defer cancel()
		st, err := host.Apply(ctx)
		if err != nil {
			// The apply failed and rolled back; the status body still
			// carries the honest per-AP state and reason.
			writeJSONAgent(w, 503, map[string]any{
				"status":     "apply-failed",
				"reason":     err.Error(),
				"wifiStatus": st,
			})
			return
		}
		writeJSONAgent(w, 200, st)
		return
	}
	job, err := h.wifiApply.Apply(r.Context(), "api:"+r.RemoteAddr, "wifi apply")
	if errors.Is(err, ErrWifiNoChange) {
		writeJSONAgent(w, 200, map[string]any{
			"status": "no-change",
			"reason": "the committed plan already matches the draft",
		})
		return
	}
	if err != nil {
		// Refusals are typed: an unreadable draft or a busy journal
		// must not look like a runtime failure.
		writeJSONAgent(w, 409, map[string]any{
			"status": "admission-refused",
			"reason": err.Error(),
		})
		return
	}
	log.Printf("wifi: admitted apply tx=%s by %s", job.TransactionID, r.RemoteAddr)
	writeJSONAgent(w, http.StatusAccepted, map[string]any{
		"status":        "admitted",
		"transactionId": job.TransactionID,
		"phase":         job.Phase,
		"confirmWindow": int(WifiConfirmWindow.Seconds()),
		"note":          "radio runs the candidate and rolls back automatically unless confirmed within the window",
	})
}

// ServeWifiConfirm handles POST /agent/v1/wifi/confirm and
// POST /agent/v1/wifi/rollback for the pending transaction.
func (h *Handler) ServeWifiConfirm(w http.ResponseWriter, r *http.Request, confirm bool) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		problem(w, 405, "method_not_allowed")
		return
	}
	if r.URL.RawQuery != "" {
		problem(w, 400, "invalid_request")
		return
	}
	if !h.authorizeWifiMutation(w, r) {
		return
	}
	if h.wifiApply == nil {
		problem(w, 501, "wifi_safe_apply_required")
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
		if err := dec.Decode(&body); err != nil || dec.Decode(new(any)) != io.EOF || !state.ValidTransactionID(body.TransactionID) {
			problem(w, 400, "invalid_request")
			return
		}
	}
	job, _, err := h.wifiApply.worker.Status()
	if err != nil || job.TransactionID == "" || (body.TransactionID != "" && job.TransactionID != body.TransactionID) {
		writeJSONAgent(w, 409, map[string]any{
			"status": "transaction-conflict",
			"reason": "no matching pending radio transaction",
		})
		return
	}
	if confirm {
		err = h.wifiApply.Confirm(job.TransactionID)
	} else {
		err = h.wifiApply.Rollback(job.TransactionID)
	}
	if err != nil {
		writeJSONAgent(w, 409, map[string]any{
			"status": "transaction-conflict",
			"reason": err.Error(),
		})
		return
	}
	log.Printf("wifi: %s tx=%s by %s", map[bool]string{true: "confirmed", false: "rolled back"}[confirm], job.TransactionID, r.RemoteAddr)
	writeJSONAgent(w, 200, map[string]any{"status": "ok"})
}
func (h *Handler) authorizeWifiMutation(w http.ResponseWriter, r *http.Request) bool {
	host, ok := h.wifiHost.(*WifiControlHost)
	if !ok || host == nil || host.Access == nil {
		problem(w, 503, "wifi_unauthorized_surface")
		return false
	}
	v := r.Header.Get("Authorization")
	if len(v) < 7 || v[:7] != "Bearer " {
		problem(w, 401, "unauthorized")
		return false
	}
	if _, err := host.Access.Authorize(v[7:], identity.ConfigureNetwork); err != nil {
		problem(w, 403, "forbidden")
		return false
	}
	return true
}
