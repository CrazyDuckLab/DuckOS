// agent/vxlan_host.go: the VXLAN dataplane IPC surface. Desired state
// is durable (0600 journal); applies flow through the canonical Safe
// Apply transaction (typed validation, anti-lockout, kernel readback,
// operator confirmation, automatic timeout rollback, crash recovery).
package agent

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/identity"
	"github.com/CrazyDuckLab/DuckOS/internal/safeapply"
	"github.com/CrazyDuckLab/DuckOS/internal/state"
	"github.com/CrazyDuckLab/DuckOS/internal/vxlan"
)

// VxlanPath is the Agent IPC route for the VXLAN surface.
const VxlanPath = "/agent/v1/vxlan"

// vxlanConfirmWindow bounds the operator confirmation.
const vxlanConfirmWindow = 5 * time.Minute

// VxlanHost owns the surface.
type VxlanHost struct {
	m      *vxlan.Manager
	Access UPnPAccess
	tx     *safeapply.Controller
}

// NewVxlanHost wires the host over the manager.
func NewVxlanHost(m *vxlan.Manager, access UPnPAccess) *VxlanHost {
	return &VxlanHost{m: m, Access: access}
}

// OpenVxlanTransaction opens the durable transaction journal + the
// safeapply controller for the manager. Fail-closed: without the
// controller the mutation surface answers 503.
func OpenVxlanTransaction(m *vxlan.Manager, dir string) (*safeapply.Controller, error) {
	txDir := dir + "/vxlan-transactions"
	// Self-heal the transaction directory: the installer's directory
	// baseline historically omitted it, so every fresh install opened
	// fail-closed (two-VM witness: lstat "no such file or directory" on
	// both guests). Create it with the agent's private-state mode.
	if err := os.MkdirAll(txDir, 0o700); err != nil {
		return nil, err
	}
	validate := func(b json.RawMessage) error {
		var cfg vxlan.Config
		if err := json.Unmarshal(b, &cfg); err != nil {
			return err
		}
		return cfg.Valid()
	}
	initial, err := json.Marshal(vxlan.Config{SchemaVersion: 1})
	if err != nil {
		return nil, err
	}
	store, err := state.Open(txDir, initial, validate)
	if err != nil {
		return nil, err
	}
	controller, err := safeapply.Open(store, vxlan.NewSafeApplyAdapter(m))
	if err != nil {
		_ = store.Close()
		return nil, err
	}
	return controller, nil
}

// SetTransaction wires the controller (production wiring).
func (h *VxlanHost) SetTransaction(tx *safeapply.Controller) { h.tx = tx }

func (h *VxlanHost) authorize(w http.ResponseWriter, r *http.Request, perm identity.Permission) bool {
	if h.Access == nil {
		problem(w, 503, "vxlan_unauthorized_surface")
		return false
	}
	v := r.Header.Get("Authorization")
	if len(v) < 7 || v[:7] != "Bearer " {
		problem(w, 401, "unauthorized")
		return false
	}
	if _, err := h.Access.Authorize(v[7:], perm); err != nil {
		problem(w, 403, "forbidden")
		return false
	}
	return true
}

// ServeVxlan answers:
//
//	GET  /agent/v1/vxlan           — desired + live readback (Observe)
//	PUT  /agent/v1/vxlan           — transactional apply (ConfigureNetwork)
//	POST /agent/v1/vxlan/confirm   — commit pending (ConfigureNetwork)
//	POST /agent/v1/vxlan/rollback  — abort pending / tear down (ConfigureNetwork)
func (h *VxlanHost) ServeVxlan(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	switch r.URL.EscapedPath() {
	case VxlanPath:
		switch r.Method {
		case http.MethodGet:
			if !h.authorize(w, r, identity.Observe) {
				return
			}
			writeJSONAgent(w, 200, h.statusDoc())
		case http.MethodPut:
			h.serveApply(w, r)
		default:
			w.Header().Set("Allow", "GET, PUT")
			problem(w, 405, "method_not_allowed")
		}
		return
	case VxlanPath + "/confirm":
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			problem(w, 405, "method_not_allowed")
			return
		}
		if !h.authorize(w, r, identity.ConfigureNetwork) {
			return
		}
		if h.tx == nil {
			writeJSONAgent(w, 503, map[string]string{"status": "vxlan-unavailable", "reason": "transactional controller is not wired"})
			return
		}
		var body struct {
			ID string `json:"id"`
		}
		raw, _ := readBoundedBody(r, 1<<10)
		if json.Unmarshal(raw, &body) != nil || body.ID == "" {
			problem(w, 400, "invalid_request")
			return
		}
		if err := h.tx.Confirm(body.ID); err != nil {
			writeJSONAgent(w, 422, map[string]any{"status": "confirm-refused", "reason": err.Error()})
			return
		}
		writeJSONAgent(w, 200, map[string]any{"status": "confirmed"})
	case VxlanPath + "/rollback":
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			problem(w, 405, "method_not_allowed")
			return
		}
		if !h.authorize(w, r, identity.ConfigureNetwork) {
			return
		}
		if h.tx == nil {
			writeJSONAgent(w, 503, map[string]string{"status": "vxlan-unavailable", "reason": "transactional controller is not wired"})
			return
		}
		snap, err := h.tx.Status()
		if err != nil {
			writeJSONAgent(w, 503, map[string]string{"status": "vxlan-recovery", "reason": "transaction journal is in recovery"})
			return
		}
		if snap.Pending == nil {
			writeJSONAgent(w, 422, map[string]string{"status": "nothing-pending"})
			return
		}
		if err := h.tx.Rollback(snap.Pending.ID); err != nil {
			writeJSONAgent(w, 422, map[string]any{"status": "rollback-failed", "reason": err.Error()})
			return
		}
		writeJSONAgent(w, 200, map[string]any{"status": "rolled-back"})
	default:
		problem(w, 404, "unknown_operation")
	}
}

// serveApply runs the transactional PUT: typed validation +
// anti-lockout + kernel apply happen inside the controller; the
// response is an awaiting-confirmation transaction.
func (h *VxlanHost) serveApply(w http.ResponseWriter, r *http.Request) {
	// The transactional apply mutates live dataplane state, so the
	// forwarded operator identity is re-authorized at the agent
	// boundary exactly like GET/confirm/rollback (the Engine bearer
	// gate and the root-only IPC socket stay in front of this).
	if !h.authorize(w, r, identity.ConfigureNetwork) {
		return
	}
	if h.tx == nil {
		writeJSONAgent(w, 503, map[string]string{"status": "vxlan-unavailable", "reason": "transactional controller is not wired; apply is refused"})
		return
	}
	if r.ContentLength > 64<<10 {
		problem(w, 413, "payload_too_large")
		return
	}
	var cfg vxlan.Config
	raw, err := readBoundedBody(r, 64<<10)
	if err != nil || json.Unmarshal(raw, &cfg) != nil {
		problem(w, 400, "invalid_request")
		return
	}
	candidate, _ := json.Marshal(cfg)
	snap, err := h.tx.Status()
	if err != nil {
		writeJSONAgent(w, 503, map[string]string{"status": "vxlan-recovery", "reason": "transaction journal is in recovery; apply refused"})
		return
	}
	if snap.Pending != nil {
		writeJSONAgent(w, 409, map[string]any{"status": "pending-transaction", "pendingID": snap.Pending.ID, "deadline": snap.Pending.Deadline})
		return
	}
	tx, err := h.tx.Apply(snap.Current.ID, candidate, "operator", "vxlan apply via API", vxlanConfirmWindow)
	if err != nil {
		if errors.Is(err, state.ErrConflict) {
			writeJSONAgent(w, 409, map[string]any{"status": "conflict", "reason": err.Error()})
			return
		}
		writeJSONAgent(w, 422, map[string]any{"status": "apply-refused", "reason": err.Error()})
		return
	}
	writeJSONAgent(w, 200, map[string]any{
		"status":      "awaiting-confirmation",
		"transaction": map[string]any{"id": tx.ID, "deadline": tx.Deadline},
	})
}

func (h *VxlanHost) statusDoc() map[string]any {
	st := h.m.Snapshot(context.Background())
	doc := map[string]any{"schemaVersion": 1, "desired": st.Desired, "live": st.Live}
	if st.LastError != "" {
		doc["lastError"] = st.LastError
	}
	return doc
}
