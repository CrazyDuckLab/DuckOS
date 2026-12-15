//go:build linux

// agent/wan_host.go: the beta.4 WAN management IPC surface.
//
//	PUBLIC -> Engine.WanProxy -> Agent IPC
//	       -> WanHost -> wan.Provider store + kernel observation
//
// Staging semantics (beta.4 milestone): configuration
// mutations validate completely and persist, and are
// reported as "staged", never as applied. Live WAN apply is
// a 🔴 РИСК operation that lands through the managed-routing
// enrollment flow and Safe Apply; the explicit apply verb
// returns 501 until that integration exists. Observation is
// read-only kernel truth.
package agent

import (
	"encoding/json"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/identity"
	"github.com/CrazyDuckLab/DuckOS/internal/network"
	"github.com/CrazyDuckLab/DuckOS/internal/wan"
)

// WanHost serves the WAN surface.
type WanHost struct {
	mu     sync.Mutex
	store  *WanStore
	Access UPnPAccess
	// network is the journal-first NetworkService. When nil
	// the apply verb reports 501 (staging-only mode).
	network *NetworkService
	// secrets is the agent vault. When nil, tunnel-mode staging
	// (PPPoE/L2TP) is refused: their credentials must live in the
	// vault, never in the provider store.
	secrets VaultSecretStore
}

// NewWanHost wires the host. network may be nil (the apply
// verb then stays 501); when wired, apply composes a
// network.Config candidate and admits it through the SAME
// journal-first pipeline the network API uses. secrets may be
// nil only for deployments that never stage PPPoE/L2TP.
func NewWanHost(store *WanStore, acc UPnPAccess, network *NetworkService, secrets VaultSecretStore) (*WanHost, error) {
	if _, err := store.Load(); err != nil {
		return nil, err
	}
	return &WanHost{store: store, Access: acc, network: network, secrets: secrets}, nil
}

// composeCandidate moved to wan_compose.go (portable, unit-tested
// off-linux). This file keeps the IPC surface.

// ServeHTTP dispatches /agent/v1/wan/*:
//
//	GET    /wan/v1/providers       -> staged configuration
//	PUT    /wan/v1/providers/{id}  -> validate + stage
//	DELETE /wan/v1/providers/{id}  -> remove from staging
//	POST   /wan/v1/apply           -> 501 (pending Safe Apply integration)
//	GET    /wan/v1/status          -> kernel observation
func (h *WanHost) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	tail := strings.Trim(strings.TrimPrefix(r.URL.EscapedPath(), WanPath), "/")
	// The engine proxy composes WanPath + "/wan/v1/" + verb;
	// strip the version segment so the canonical verb reaches
	// the switch.
	if strings.HasPrefix(tail, "wan/v1/") {
		tail = strings.TrimPrefix(tail, "wan/v1/")
	}
	switch {
	case r.Method == http.MethodGet && tail == "providers":
		h.authorized(w, r, identity.Observe, h.handleGetProviders)
	case r.Method == http.MethodGet && tail == "status":
		h.authorized(w, r, identity.Observe, h.handleStatus)
	case r.Method == http.MethodGet && strings.HasPrefix(tail, "providers/") && strings.HasSuffix(tail, "/diagnostics"):
		id := strings.TrimSuffix(strings.TrimPrefix(tail, "providers/"), "/diagnostics")
		h.authorized(w, r, identity.Observe, func(w http.ResponseWriter, r *http.Request) {
			h.handleDiagnostics(w, r, id)
		})
	case r.Method == http.MethodPut && strings.HasPrefix(tail, "providers/"):
		id := strings.TrimPrefix(tail, "providers/")
		h.authorized(w, r, identity.ConfigureNetwork, func(w http.ResponseWriter, r *http.Request) {
			h.handlePut(w, r, id)
		})
	case r.Method == http.MethodDelete && strings.HasPrefix(tail, "providers/"):
		id := strings.TrimPrefix(tail, "providers/")
		h.authorized(w, r, identity.ConfigureNetwork, func(w http.ResponseWriter, r *http.Request) {
			h.handleDelete(w, r, id)
		})
	case r.Method == http.MethodPost && tail == "apply":
		h.authorized(w, r, identity.ConfigureNetwork, h.handleApply)
	case r.Method == http.MethodPost && (tail == "confirm" || tail == "rollback"):
		h.authorized(w, r, identity.ConfigureNetwork, func(w http.ResponseWriter, r *http.Request) {
			h.handleTxControl(w, r, tail)
		})
	default:
		w.Header().Set("Allow", "GET, PUT, DELETE, POST")
		fwrProblem(w, 404, "not_found", "WAN endpoint not found.")
	}
}

func (h *WanHost) authorized(w http.ResponseWriter, r *http.Request, perm identity.Permission, next http.HandlerFunc) {
	v := r.Header.Get("Authorization")
	if len(v) < 7 || v[:7] != "Bearer " {
		fwrProblem(w, 401, "unauthorized", "Bearer token is required.")
		return
	}
	if _, err := h.Access.Authorize(v[7:], perm); err != nil {
		fwrProblem(w, 403, "forbidden", "Required permission is missing.")
		return
	}
	next(w, r)
}

func (h *WanHost) providers() []wan.Provider {
	ps, err := h.store.Load()
	if err != nil {
		return nil
	}
	return ps
}

func (h *WanHost) handleGetProviders(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	defer h.mu.Unlock()
	ps := h.providers()
	if ps == nil {
		ps = []wan.Provider{}
	}
	writeFwrJSON(w, http.StatusOK, map[string]any{
		"providers":  ps,
		"applied":    false,
		"note":       "staged configuration; apply runs through the journal-first Safe Apply pipeline and rolls back automatically unless confirmed",
		"observedAt": time.Now().UTC().Format(time.RFC3339),
	})
}

func (h *WanHost) handlePut(w http.ResponseWriter, r *http.Request, id string) {
	defer r.Body.Close()
	var body struct {
		Provider wan.Provider `json:"provider"`
		// Password is a one-shot plaintext credential. It is sealed
		// into the vault immediately and never persisted to the
		// provider store or any log; the stored provider keeps only
		// the vault reference.
		Password string `json:"password,omitempty"`
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, 64<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		fwrProblem(w, 400, "invalid_request", "Provider body is not valid JSON.")
		return
	}
	if body.Provider.ID == "" {
		body.Provider.ID = id
	}
	if body.Provider.ID != id {
		fwrProblem(w, 400, "invalid_request", "Provider id does not match the URL.")
		return
	}
	if body.Password != "" && len(body.Password) > 256 {
		fwrProblem(w, 400, "invalid_request", "Password exceeds 256 bytes.")
		return
	}
	if (body.Provider.Mode == wan.ModePPPoE || body.Provider.Mode == wan.ModeL2TP) && body.Password != "" {
		if h.secrets == nil {
			fwrProblem(w, 503, "vault_unavailable", "The agent vault is unavailable; a tunnel credential cannot be stored.")
			return
		}
		ref, err := h.secrets.Put("wan-"+id, "wan/"+string(body.Provider.Mode), []byte(body.Password))
		if err != nil {
			fwrProblem(w, 503, "vault_unavailable", "Sealing the credential failed: "+err.Error())
			return
		}
		encoded, err := MarshalPasswordRef(ref)
		if err != nil {
			fwrProblem(w, 500, "internal", "Reference encoding failed.")
			return
		}
		switch body.Provider.Mode {
		case wan.ModePPPoE:
			body.Provider.PPPoE.PasswordRef = encoded
		case wan.ModeL2TP:
			body.Provider.L2TP.PasswordRef = encoded
		}
	}
	clear([]byte(body.Password))
	body.Password = ""
	if err := wan.ValidProviderComplete(body.Provider); err != nil {
		fwrProblem(w, 400, "invalid_request", err.Error())
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	ps := h.providers()
	replaced := false
	for i := range ps {
		if ps[i].ID == id {
			ps[i] = body.Provider
			replaced = true
			break
		}
	}
	if !replaced {
		ps = append(ps, body.Provider)
	}
	if err := h.store.Save(ps); err != nil {
		fwrProblem(w, 500, "persist_failed", err.Error())
		return
	}
	log.Printf("wan: staged provider %s mode=%s (by %s)", id, body.Provider.Mode, clientAddrOf(r))
	writeFwrJSON(w, http.StatusOK, map[string]any{
		"status":  "staged",
		"applied": false,
	})
}

func (h *WanHost) handleDelete(w http.ResponseWriter, r *http.Request, id string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	ps := h.providers()
	out := ps[:0]
	found := false
	for _, p := range ps {
		if p.ID == id {
			found = true
			continue
		}
		out = append(out, p)
	}
	if !found {
		writeFwrJSON(w, http.StatusOK, map[string]any{"status": "absent"})
		return
	}
	if err := h.store.Save(out); err != nil {
		fwrProblem(w, 500, "persist_failed", err.Error())
		return
	}
	log.Printf("wan: removed staged provider %s (by %s)", id, clientAddrOf(r))
	writeFwrJSON(w, http.StatusOK, map[string]any{"status": "removed"})
}

// handleApply admits the staged provider through the
// journal-first network pipeline: compose candidate →
// SubmitCandidate (validate, journal, apply via networkd,
// verify, confirmation window, automatic rollback).
// 🔴 РИСК by design: the confirmation window and rollback
// are the management-access protection, and the managed
// routing adapter refuses destructive changes to the
// management interface upstream.
func (h *WanHost) handleApply(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()
	var body struct {
		ID string `json:"id"`
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, 4<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil || body.ID == "" {
		fwrProblem(w, 400, "invalid_request", "Body must be {\"id\":string}.")
		return
	}
	h.mu.Lock()
	networkSvc := h.network
	h.mu.Unlock()
	if networkSvc == nil {
		fwrProblem(w, 501, "not_implemented",
			"Live WAN apply is not wired on this agent: the journal-first network service is unavailable.")
		return
	}
	current, revision, err := networkSvc.CurrentCandidate()
	if err != nil {
		fwrProblem(w, 503, "journal_unavailable", err.Error())
		return
	}
	providers := h.providers()
	var provider *wan.Provider
	for i := range providers {
		if providers[i].ID == body.ID {
			provider = &providers[i]
			break
		}
	}
	if provider == nil {
		fwrProblem(w, 404, "not_found", "No staged provider with this id.")
		return
	}
	candidate, err := composeWANCandidate(current, *provider)
	if err != nil {
		fwrProblem(w, 422, "invalid_candidate", err.Error())
		return
	}
	job, err := networkSvc.SubmitCandidate(revision, "", candidate, "api:"+clientAddrOf(r), "wan apply "+provider.ID, 300*time.Second)
	if err != nil {
		fwrProblem(w, 409, "admission_conflict", err.Error())
		return
	}
	log.Printf("wan: applied provider %s (tx=%s, by %s)", provider.ID, job.RequestID, clientAddrOf(r))
	writeFwrJSON(w, http.StatusAccepted, map[string]any{
		"status": "admitted",
		// The transaction id IS the submitted request id (the engine stores
		// it as the transaction id). Job.TransactionID is only synced
		// from the pending snapshot by State() later — reading it here
		// returned an empty string and the operator could not confirm
		// within the window (two-VM witness on duck-lab-a).
		"transactionId": job.RequestID,
		"phase":         job.Phase,
		"note":          "applied via the journal-first network pipeline; it rolls back automatically unless confirmed",
	})
}

// handleTxControl drives the confirmation window of a WAN Safe
// Apply transaction: confirm keeps the new uplink, rollback restores
// the previous one immediately.
func (h *WanHost) handleTxControl(w http.ResponseWriter, r *http.Request, verb string) {
	defer r.Body.Close()
	var body struct {
		TransactionID string `json:"transactionId"`
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, 4<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil || body.TransactionID == "" {
		fwrProblem(w, 400, "invalid_request", "Body must be {\"transactionId\":string}.")
		return
	}
	h.mu.Lock()
	networkSvc := h.network
	h.mu.Unlock()
	if networkSvc == nil {
		fwrProblem(w, 501, "not_implemented", "The journal-first network service is unavailable on this agent.")
		return
	}
	switch verb {
	case "confirm":
		networkSvc.ConfirmTransaction(body.TransactionID)
		log.Printf("wan: confirm requested for %s (by %s)", body.TransactionID, clientAddrOf(r))
	case "rollback":
		networkSvc.RollbackTransaction(body.TransactionID)
		log.Printf("wan: rollback requested for %s (by %s)", body.TransactionID, clientAddrOf(r))
	}
	writeFwrJSON(w, http.StatusAccepted, map[string]any{
		"status":        "accepted",
		"transactionId": body.TransactionID,
		"action":        verb,
	})
}

func (h *WanHost) handleStatus(w http.ResponseWriter, r *http.Request) {
	link := r.URL.Query().Get("link")
	obs := wan.Observe(link)
	if obs == nil {
		obs = []wan.Observation{}
	}
	// Dialled uplinks: report the stable ppp device (address, DNS,
	// default route ownership) for every PPP provider in the current
	// journaled candidate. A missing device is an honest empty
	// observation, never a synthesized up.
	ppp := []wan.PPPObservation{}
	if h.network != nil {
		if current, _, err := h.network.CurrentCandidate(); err == nil {
			if cfg, derr := network.Decode(current); derr == nil {
				for _, iface := range cfg.Interfaces {
					if iface.PPP == nil {
						continue
					}
					ppp = append(ppp, wan.ObservePPP(network.PPPDeviceName(iface)))
				}
			}
		}
	}
	writeFwrJSON(w, http.StatusOK, map[string]any{
		"observations": obs,
		"ppp":          ppp,
		"observedAt":   time.Now().UTC().Format(time.RFC3339),
	})
}
