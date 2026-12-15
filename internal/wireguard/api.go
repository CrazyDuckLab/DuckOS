package wireguard

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"

	"github.com/CrazyDuckLab/DuckOS/internal/identity"
	"github.com/CrazyDuckLab/DuckOS/internal/persist"
)

// Access is the narrow contract the WireGuard API uses for
// authorisation. The implementation is provided by the identity
// service; the API never inspects tokens directly.
type Access interface {
	Authorize(token string, p identity.Permission) (identity.User, error)
}

// CatalogPersistence is the narrow contract the WireGuard API uses to
// record server and peer revisions. The catalog is the only durable
// source of truth for these records.
type CatalogPersistence interface {
	UpsertServer(ctx context.Context, server Server) error
	RemoveServer(ctx context.Context, id string) error
	UpsertPeer(ctx context.Context, peer Peer) error
	RemovePeer(ctx context.Context, id string) error
	Server(ctx context.Context, id string) (Server, error)
	Peer(ctx context.Context, id string) (Peer, error)
	ListServers(ctx context.Context) ([]Server, error)
	ListPeers(ctx context.Context, serverID string) ([]Peer, error)
}

// API is the loopback HTTP surface for the WireGuard service. The
// service is enabled on the Agent loopback alongside the network
// service. It never logs key bytes, even on the failure path.
type API struct {
	mu      sync.Mutex
	Access  Access
	Catalog CatalogPersistence
	Adapter *KernelAdapter
	// Intents is the durable pending-intent journal (F1): every
	// mutation is staged before any kernel effect so a crash between
	// the effect and the durable commit leaves an explicit recovery
	// witness. Nil keeps the mutation surface fail-closed.
	Intents IntentJournal
	Prefix  string
}

// errIntentsUnwired marks the fail-closed mutation surface without a
// wired durable intent journal (a service-level misconfiguration, not
// a caller mistake).
var errIntentsUnwired = errors.New("wireguard: durable intent journal is not wired; mutations are refused")

// intents returns the journal or an error keeping mutations
// fail-closed without it.
func (a *API) intents() (IntentJournal, error) {
	if a.Intents == nil {
		return nil, errIntentsUnwired
	}
	return a.Intents, nil
}

// ServeHTTP dispatches /wireguard/v1/{servers,peers} and refuses
// anything else.
func (a *API) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if a.Access == nil || a.Catalog == nil || a.Adapter == nil {
		problem(w, 500, "wireguard_unavailable", "WireGuard service is not enabled.")
		return
	}
	path := r.URL.Path
	switch {
	case strings.HasPrefix(path, a.Prefix+"servers"):
		a.serveServers(w, r)
	case strings.HasPrefix(path, a.Prefix+"peers"):
		a.servePeers(w, r)
	default:
		problem(w, 404, "not_found", "Unknown wireguard operation.")
	}
}

func (a *API) serveServers(w http.ResponseWriter, r *http.Request) {
	if _, err := a.Access.Authorize(extractToken(r), identity.ConfigureNetwork); err != nil {
		problem(w, 403, "forbidden", "Network write permission is required.")
		return
	}
	id := strings.TrimPrefix(r.URL.Path, a.Prefix+"servers")
	switch {
	case id == "" && r.Method == http.MethodGet:
		servers, err := a.Catalog.ListServers(r.Context())
		if err != nil {
			problem(w, 503, "wireguard_unavailable", "WireGuard catalog is unavailable.")
			return
		}
		writeJSON(w, 200, servers)
	case id == "" && r.Method == http.MethodPost:
		var server Server
		if err := decodeJSON(r, &server); err != nil {
			problem(w, 400, "invalid_request", "Invalid WireGuard server payload.")
			return
		}
		if err := a.upsertServer(r.Context(), server); err != nil {
			if errors.Is(err, errIntentsUnwired) {
				problem(w, 503, "wireguard_unavailable", err.Error())
				return
			}
			problem(w, 422, "invalid_server", err.Error())
			return
		}
		writeJSON(w, 201, server)
	case strings.HasSuffix(id, "/export") && r.Method == http.MethodGet:
		// /wireguard/v1/servers/{id}/export returns the
		// rendered wg-quick configuration with the private
		// key redacted. Authorization is the same
		// ConfigureNetwork gate as the rest of the server
		// surface; secret export is intentionally NOT
		// available here.
		serverID := strings.TrimSuffix(strings.TrimPrefix(id, "/"), "/export")
		server, err := a.Catalog.Server(r.Context(), serverID)
		if err != nil {
			problem(w, 404, "not_found", "WireGuard server not found.")
			return
		}
		peers, err := a.Catalog.ListPeers(r.Context(), serverID)
		if err != nil {
			problem(w, 503, "wireguard_unavailable", "WireGuard catalog rejected the peer listing.")
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(200)
		_, _ = w.Write([]byte(ExportServerConfig(server, peers)))
	case id != "" && r.Method == http.MethodGet:
		server, err := a.Catalog.Server(r.Context(), strings.TrimPrefix(id, "/"))
		if err != nil {
			problem(w, 404, "not_found", "WireGuard server not found.")
			return
		}
		writeJSON(w, 200, server)
	case id != "" && r.Method == http.MethodPut:
		var server Server
		if err := decodeJSON(r, &server); err != nil {
			problem(w, 400, "invalid_request", "Invalid WireGuard server payload.")
			return
		}
		if server.ID != strings.TrimPrefix(id, "/") {
			problem(w, 409, "conflict", "Server ID does not match the URL.")
			return
		}
		if err := a.upsertServer(r.Context(), server); err != nil {
			if errors.Is(err, errIntentsUnwired) {
				problem(w, 503, "wireguard_unavailable", err.Error())
				return
			}
			problem(w, 422, "invalid_server", err.Error())
			return
		}
		writeJSON(w, 200, server)
	case id != "" && r.Method == http.MethodDelete:
		if err := a.removeServer(r.Context(), strings.TrimPrefix(id, "/")); err != nil {
			problem(w, 503, "wireguard_unavailable", err.Error())
			return
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	default:
		w.Header().Set("Allow", "GET, POST, PUT, DELETE")
		problem(w, 405, "method_not_allowed", "Method is not supported for this server.")
	}
}

func (a *API) servePeers(w http.ResponseWriter, r *http.Request) {
	if _, err := a.Access.Authorize(extractToken(r), identity.ConfigureNetwork); err != nil {
		problem(w, 403, "forbidden", "Network write permission is required.")
		return
	}
	id := strings.TrimPrefix(r.URL.Path, a.Prefix+"peers")
	switch {
	case id == "" && r.Method == http.MethodGet:
		// List all peers for the supplied server. The
		// caller pins the server with ?server=ID so the
		// catalog never returns the global peer list.
		serverID := r.URL.Query().Get("server")
		if serverID == "" {
			problem(w, 400, "invalid_request", "WireGuard peer listing requires ?server=ID.")
			return
		}
		peers, err := a.Catalog.ListPeers(r.Context(), serverID)
		if err != nil {
			problem(w, 503, "wireguard_unavailable", "WireGuard catalog rejected the peer listing.")
			return
		}
		writeJSON(w, 200, peers)
	case id == "" && r.Method == http.MethodPost:
		var peer Peer
		if err := decodeJSON(r, &peer); err != nil {
			problem(w, 400, "invalid_request", "Invalid WireGuard peer payload.")
			return
		}
		if err := peer.Validate(peer.ServerID); err != nil {
			problem(w, 422, "invalid_peer", err.Error())
			return
		}
		if err := a.upsertPeer(r.Context(), peer); err != nil {
			if errors.Is(err, errIntentsUnwired) {
				problem(w, 503, "wireguard_unavailable", err.Error())
				return
			}
			problem(w, 422, "invalid_peer", err.Error())
			return
		}
		writeJSON(w, 201, peer)
	case id != "" && r.Method == http.MethodGet:
		peer, err := a.Catalog.Peer(r.Context(), strings.TrimPrefix(id, "/"))
		if err != nil {
			problem(w, 404, "not_found", "WireGuard peer not found.")
			return
		}
		// The vault reference is secret-side metadata: the dashboard
		// shows digests only, and the edit form cannot re-emit it. The
		// GET response redacts it (the upsert preserves the stored
		// value server-side — audit: peer edit preservation).
		peer.PresharedKeyRef = nil
		writeJSON(w, 200, peer)
	case id != "" && r.Method == http.MethodPut:
		var peer Peer
		if err := decodeJSON(r, &peer); err != nil {
			problem(w, 400, "invalid_request", "Invalid WireGuard peer payload.")
			return
		}
		if peer.ID != strings.TrimPrefix(id, "/") {
			problem(w, 409, "conflict", "Peer ID does not match the URL.")
			return
		}
		if err := peer.Validate(peer.ServerID); err != nil {
			problem(w, 422, "invalid_peer", err.Error())
			return
		}
		if err := a.upsertPeer(r.Context(), peer); err != nil {
			if errors.Is(err, errIntentsUnwired) {
				problem(w, 503, "wireguard_unavailable", err.Error())
				return
			}
			problem(w, 422, "invalid_peer", err.Error())
			return
		}
		writeJSON(w, 200, peer)
	case id != "" && r.Method == http.MethodDelete:
		peerID := strings.TrimPrefix(id, "/")
		// The kernel adapter needs both the
		// serverID (to find the interface) and the
		// public key (to identify the peer). The
		// catalog is the source of truth.
		if err := a.removePeer(r.Context(), peerID); err != nil {
			if strings.Contains(err.Error(), "not found") {
				problem(w, 404, "not_found", "WireGuard peer not found.")
				return
			}
			problem(w, 503, "wireguard_unavailable", err.Error())
			return
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	default:
		w.Header().Set("Allow", "GET, POST, PUT, DELETE")
		problem(w, 405, "method_not_allowed", "Method is not supported for this peer.")
	}
}

// clearOnPreflight clears the staged intent when the kernel adapter
// refused the mutation in preflight (errPreflightRefusal): no kernel
// effect happened, so the intent is not recovery evidence but a brick —
// every later mutation would be refused with ErrIntentPending until a
// restart (live witness: the F-16 duplicate-key refusal left
// pending.json staged and the whole WG surface returned "an earlier
// intent is still pending" until the next restart). Any other error
// keeps the intent: the effect may be partial and the journal is the
// recovery witness. A failed clear surfaces: the stale intent triggers
// the boot recovery honestly instead of faking a clean journal.
func clearOnPreflight(journal IntentJournal, err error) error {
	if !errors.Is(err, errPreflightRefusal) {
		return err
	}
	if clearErr := journal.ClearIntent(); clearErr != nil {
		return fmt.Errorf("%w (and the staged intent clear failed: %v — the boot recovery will resolve it)", err, clearErr)
	}
	return err
}

// upsertPeer applies the peer to the kernel and persists it
// in the catalog. The two operations are kept ordered: the
// kernel is updated first so a partial write to the catalog
// never advertises a peer that the kernel cannot honour.
// upsertPeer mirrors the server orchestration: stage → kernel effect →
// durable commit, with the kernel undone when the durable commit is
// rejected and the staged intent kept when even the undo fails.
func (a *API) upsertPeer(ctx context.Context, peer Peer) error {
	if err := peer.Validate(peer.ServerID); err != nil {
		return err
	}
	// Preserve the fields the dashboard cannot carry: the PSK vault
	// reference (the dashboard shows digests only — the client never
	// sees the ref) and the expiry (the peer form does not render it).
	// An absent field in the PUT body means "keep the stored value",
	// not "clear" — clearing a PSK requires the dedicated PSK surface
	// (audit: peer edit dropped both, live witness).
	if existing, err := a.Catalog.Peer(ctx, peer.ID); err == nil {
		if peer.PresharedKeyRef == nil && existing.PresharedKeyRef != nil {
			ref := *existing.PresharedKeyRef
			peer.PresharedKeyRef = &ref
		}
		if peer.ExpiresAt == "" && existing.ExpiresAt != "" {
			peer.ExpiresAt = existing.ExpiresAt
		}
		if peer.CreatedAt.IsZero() {
			peer.CreatedAt = existing.CreatedAt
		}
	}
	journal, err := a.intents()
	if err != nil {
		return err
	}
	before, hadBefore, err := a.catalogPeer(ctx, peer.ID)
	if err != nil {
		return err
	}
	if err := journal.StageIntent(IntentUpsertPeer, beforeIf(hadBefore, before), peer); err != nil {
		return err
	}
	if err := a.Adapter.ApplyPeer(ctx, peer); err != nil {
		// Partial effect possible; the staged intent stays as recovery
		// evidence (mirror of the server path). The error surfaces
		// verbatim to the operator AND to the journal — an undiagnosable
		// peer-edit failure wasted a whole acceptance cycle.
		log.Printf("wireguard: peer %s apply failed: %v", peer.ID, err)
		return clearOnPreflight(journal, err)
	}
	if err := a.Catalog.UpsertPeer(ctx, peer); err != nil {
		if errors.Is(err, persist.ErrUncertain) {
			return fmt.Errorf("wireguard: catalog commit outcome is uncertain; recovery evidence kept: %w", err)
		}
		if undoErr := a.undoPeerUpsert(ctx, before, hadBefore, peer); undoErr != nil {
			return fmt.Errorf("wireguard: catalog commit failed and the kernel undo failed; recovery required on restart: %w (undo: %v)", err, undoErr)
		}
		_ = journal.ClearIntent()
		return fmt.Errorf("wireguard: catalog rejected the commit; the kernel was restored to the previous state: %w", err)
	}
	return journal.ClearIntent()
}

func (a *API) undoPeerUpsert(ctx context.Context, before *Peer, hadBefore bool, next Peer) error {
	if hadBefore {
		return a.Adapter.ApplyPeer(ctx, *before)
	}
	// A create-interrupt whose target server is absent on this host
	// provably had no kernel effect (the serverLookup refuses before
	// any mutation — live witness: an intent staged against a foreign
	// server id bricked the whole WG surface because the undo kept
	// failing). The catalog never held the peer either; the removal is
	// a provably safe no-op.
	// The adapter's tolerant remove: an absent target server proves
	// the mutation had no kernel effect; an absent peer is a no-op.
	return a.Adapter.RemovePeerForUndo(ctx, Peer{ID: next.ID, ServerID: next.ServerID, PublicKey: next.PublicKey})
}

// removeServer stages the removed server AND its peers (the full
// before-state), applies the kernel teardown, and commits the catalog
// removal. A catalog rejection is undone by re-applying the full
// before-state; an undo failure keeps the staged intent for the next
// start.
func (a *API) removeServer(ctx context.Context, id string) error {
	journal, err := a.intents()
	if err != nil {
		return err
	}
	removed, err := a.Catalog.Server(ctx, id)
	if err != nil {
		return fmt.Errorf("wireguard: server %s not found", id)
	}
	// Collect the full before-image BEFORE any effect; a catalog read
	// failure refuses the removal instead of staging a partial
	// before-image that could not restore the server faithfully.
	peers, err := a.Catalog.ListPeers(ctx, id)
	if err != nil {
		return fmt.Errorf("wireguard: before-image incomplete (peer list read failed): %w", err)
	}
	before := removedServerState{Server: removed, Peers: peers}
	iface := removed.Interface
	if err := journal.StageIntent(IntentRemoveServer, before, map[string]string{"id": id, "interface": iface}); err != nil {
		return err
	}
	if err := a.Adapter.RemoveServer(ctx, Server{Interface: iface}); err != nil {
		// The interface is already removed at this stage — a partial
		// effect happened, so the intent is KEPT as recovery evidence
		// (audit: TestAuditWGPartialServerRemovalKeepsRecovery). A
		// preflight refusal had no effect and must not brick the
		// journal.
		return clearOnPreflight(journal, err)
	}
	if err := a.Catalog.RemoveServer(ctx, id); err != nil {
		if errors.Is(err, persist.ErrUncertain) {
			return fmt.Errorf("wireguard: catalog commit outcome is uncertain; recovery evidence kept: %w", err)
		}
		if undoErr := a.undoServerRemove(ctx, before); undoErr != nil {
			return fmt.Errorf("wireguard: catalog commit failed and the kernel undo failed; recovery required on restart: %w (undo: %v)", err, undoErr)
		}
		_ = journal.ClearIntent()
		return fmt.Errorf("wireguard: catalog rejected the commit; the kernel was restored to the previous state: %w", err)
	}
	return journal.ClearIntent()
}

func (a *API) undoServerRemove(ctx context.Context, before removedServerState) error {
	if err := a.Adapter.ApplyServer(ctx, before.Server); err != nil {
		return err
	}
	for _, p := range before.Peers {
		if err := a.Adapter.ApplyPeer(ctx, p); err != nil {
			return err
		}
	}
	return nil
}

type removedServerState struct {
	Server Server `json:"server"`
	Peers  []Peer `json:"peers"`
}

// removePeer mirrors removeServer for a single peer.
func (a *API) removePeer(ctx context.Context, id string) error {
	journal, err := a.intents()
	if err != nil {
		return err
	}
	existing, err := a.Catalog.Peer(ctx, id)
	if err != nil {
		return fmt.Errorf("wireguard: peer %s not found", id)
	}
	if err := journal.StageIntent(IntentRemovePeer, existing, map[string]string{"id": id}); err != nil {
		return err
	}
	if err := a.Adapter.RemovePeer(ctx, existing); err != nil {
		// Partial effect possible after the peer was removed from the
		// kernel; the intent stays as recovery evidence — except a
		// preflight refusal, which provably had no effect.
		return clearOnPreflight(journal, err)
	}
	if err := a.Catalog.RemovePeer(ctx, id); err != nil {
		if errors.Is(err, persist.ErrUncertain) {
			return fmt.Errorf("wireguard: catalog commit outcome is uncertain; recovery evidence kept: %w", err)
		}
		if undoErr := a.Adapter.ApplyPeer(ctx, existing); undoErr != nil {
			return fmt.Errorf("wireguard: catalog commit failed and the kernel undo failed; recovery required on restart: %w (undo: %v)", err, undoErr)
		}
		_ = journal.ClearIntent()
		return fmt.Errorf("wireguard: catalog rejected the commit; the kernel was restored to the previous state: %w", err)
	}
	return journal.ClearIntent()
}

// RecoverPendingIntents completes an interrupted mutation at startup:
// the staged intent carries the before-state, so the kernel is restored
// to it and the catalog is forced to match before the regular
// reconcile runs. An unreadable journal fails closed.
func (a *API) RecoverPendingIntents(ctx context.Context) error {
	journal, err := a.intents()
	if err != nil {
		return err
	}
	pending, ok, err := journal.LoadIntent()
	if err != nil {
		return err
	}
	if !ok {
		return nil
	}
	var recoverErr error
	switch pending.Op {
	case IntentUpsertServer:
		var before *Server
		if len(pending.Before) > 0 {
			before = &Server{}
			if json.Unmarshal(pending.Before, before) != nil {
				return fmt.Errorf("wireguard: pending %s carries an unreadable before-state", pending.Op)
			}
			recoverErr = a.undoServerUpsert(ctx, before, true, Server{Interface: before.Interface})
			if recoverErr == nil {
				recoverErr = a.Catalog.UpsertServer(ctx, *before)
			}
		} else {
			var next Server
			_ = json.Unmarshal(pending.Next, &next)
			recoverErr = a.undoServerUpsert(ctx, nil, false, next)
			if recoverErr == nil {
				// Same absence-is-convergence contract as the peer
				// branch: the interrupted create's server was never
				// committed, so a not-found removal is the target state.
				if rmErr := a.Catalog.RemoveServer(ctx, next.ID); rmErr != nil && !errors.Is(rmErr, ErrServerNotFound) {
					recoverErr = rmErr
				}
			}
		}
	case IntentRemoveServer:
		var before removedServerState
		if json.Unmarshal(pending.Before, &before) != nil {
			return fmt.Errorf("wireguard: pending %s carries an unreadable before-state", pending.Op)
		}
		// The catalog removal is already durable; the adapter's peer
		// path resolves the interface through the catalog, so restore
		// the snapshot (server + full peer list) into the catalog
		// FIRST, then re-apply the runtime
		// (audit: TestAuditWGRecoverRemovedServerWithPeers).
		recoverErr = a.Catalog.UpsertServer(ctx, before.Server)
		if recoverErr == nil {
			for _, peer := range before.Peers {
				if recoverErr = a.Catalog.UpsertPeer(ctx, peer); recoverErr != nil {
					break
				}
			}
		}
		if recoverErr == nil {
			recoverErr = a.undoServerRemove(ctx, before)
		}
	case IntentUpsertPeer:
		var before *Peer
		if len(pending.Before) > 0 {
			before = &Peer{}
			if json.Unmarshal(pending.Before, before) != nil {
				return fmt.Errorf("wireguard: pending %s carries an unreadable before-state", pending.Op)
			}
			recoverErr = a.undoPeerUpsert(ctx, before, true, *before)
			if recoverErr == nil {
				recoverErr = a.Catalog.UpsertPeer(ctx, *before)
			}
		} else {
			var next Peer
			_ = json.Unmarshal(pending.Next, &next)
			recoverErr = a.undoPeerUpsert(ctx, nil, false, next)
			if recoverErr == nil {
				// Completing an interrupted create targets the state
				// "peer absent"; the peer was never committed, so the
				// catalog's absence IS convergence, not failure (live
				// witness: the F-16 brick — the recovery failed on
				// "peer not found", the WG service refused to start,
				// and the intent outlived reboots).
				if rmErr := a.Catalog.RemovePeer(ctx, next.ID); rmErr != nil && !errors.Is(rmErr, ErrPeerNotFound) {
					recoverErr = rmErr
				}
			}
		}
	case IntentRemovePeer:
		var before Peer
		if json.Unmarshal(pending.Before, &before) != nil {
			return fmt.Errorf("wireguard: pending %s carries an unreadable before-state", pending.Op)
		}
		recoverErr = a.Adapter.ApplyPeer(ctx, before)
		if recoverErr == nil {
			recoverErr = a.Catalog.UpsertPeer(ctx, before)
		}
	default:
		return fmt.Errorf("wireguard: pending intent carries an unknown op %q", pending.Op)
	}
	if recoverErr != nil {
		return fmt.Errorf("wireguard: pending %s recovery failed; the intent stays staged: %w", pending.Op, recoverErr)
	}
	return journal.ClearIntent()
}

func (a *API) catalogPeer(ctx context.Context, id string) (*Peer, bool, error) {
	p, err := a.Catalog.Peer(ctx, id)
	if err != nil {
		return nil, false, nil
	}
	return &p, true, nil
}

// upsertServer stages the durable intent (recording the previous
// server), applies the kernel effect, and only then commits the
// catalog record. A catalog rejection after a successful kernel effect
// is UNDONE on the kernel before the error surfaces; an undo failure
// keeps the staged intent so the next start completes the recovery
// (F1: journal-before-effects with real undo, not a restart-reconcile
// hand-wave).
func (a *API) upsertServer(ctx context.Context, server Server) error {
	if err := server.Validate(); err != nil {
		return err
	}
	journal, err := a.intents()
	if err != nil {
		return err
	}
	before, hadBefore, err := a.catalogServer(ctx, server.ID)
	if err != nil {
		return err
	}
	if err := journal.StageIntent(IntentUpsertServer, beforeIf(hadBefore, before), server); err != nil {
		return err
	}
	if err := a.Adapter.ApplyServer(ctx, server); err != nil {
		// The link is already up by the time a config-write failure
		// surfaces: a partial effect happened, so the staged intent is
		// KEPT as recovery evidence and the undo completes on restart
		// (audit: TestAuditWGPartialApplyRetainsRecovery). A preflight
		// refusal is the exception: no effect happened, so keeping the
		// intent would only brick the surface.
		return clearOnPreflight(journal, err)
	}
	if err := a.Catalog.UpsertServer(ctx, server); err != nil {
		if errors.Is(err, persist.ErrUncertain) {
			// The rename applied — the catalog probably carries the new
			// record; undoing the kernel would fabricate a clean result
			// from an unknown state. Keep the intent as recovery
			// evidence and report honestly
			// (audit: TestAuditWGUncertainCommitKeepsRecoveryEvidence).
			return fmt.Errorf("wireguard: catalog commit outcome is uncertain; recovery evidence kept: %w", err)
		}
		if undoErr := a.undoServerUpsert(ctx, before, hadBefore, server); undoErr != nil {
			return fmt.Errorf("wireguard: catalog commit failed and the kernel undo failed; recovery required on restart: %w (undo: %v)", err, undoErr)
		}
		_ = journal.ClearIntent()
		return fmt.Errorf("wireguard: catalog rejected the commit; the kernel was restored to the previous state: %w", err)
	}
	return journal.ClearIntent()
}

func (a *API) undoServerUpsert(ctx context.Context, before *Server, hadBefore bool, next Server) error {
	if hadBefore {
		return a.Adapter.ApplyServer(ctx, *before)
	}
	return a.Adapter.RemoveServer(ctx, Server{Interface: next.Interface})
}

// catalogServer reads one server from the catalog; a missing record is
// an honest (nil, false, nil).
func (a *API) catalogServer(ctx context.Context, id string) (*Server, bool, error) {
	srv, err := a.Catalog.Server(ctx, id)
	if err != nil {
		return nil, false, nil // absent is a normal before-state
	}
	return &srv, true, nil
}

func beforeIf[T any](ok bool, v *T) any {
	if ok {
		return *v
	}
	return nil
}

func serverInterfaceByID(id string, catalog CatalogPersistence) string {
	id = strings.TrimPrefix(id, "/")
	server, err := catalog.Server(context.Background(), id)
	if err != nil {
		return ""
	}
	return server.Interface
}

func extractToken(r *http.Request) string {
	v := r.Header.Get("Authorization")
	if !strings.HasPrefix(v, "Bearer ") {
		return ""
	}
	return strings.TrimPrefix(v, "Bearer ")
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func problem(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}

func decodeJSON(r *http.Request, v any) error {
	if r.ContentLength > 1<<20 {
		return errors.New("payload exceeds 1 MiB")
	}
	if r.Method == http.MethodGet {
		return errors.New("GET requests cannot contain bodies")
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("read body: %w", err)
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}
