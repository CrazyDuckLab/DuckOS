// Package wireguard durable catalog (DV01 source-backed lister).
//
// FileCatalog persists the durable Server and Peer records
// to a 0600-mode JSON file under a parent directory that is
// fsync-ed on every commit. The catalog is the only source of
// truth the WireGuard listers read from; without it
// /api/v1/objects/wireguard.* returns engine_unavailable per
// the audit's honest-gap policy.
//
// On read the catalog returns the durable records verbatim;
// secret key bytes are never persisted in the catalog (the
// private key is a vault reference only).
package wireguard

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/persist"
	"github.com/CrazyDuckLab/DuckOS/internal/privatefile"
)

// FileCatalog is the on-disk Server/Peer catalog. It is safe
// for concurrent use; reads and writes are serialised under
// a single mutex plus the per-write file+directory fsync.
type FileCatalog struct {
	dir  string
	path string
	mu   sync.Mutex
	// uncertain latches an unconfirmable commit: the rename applied, so
	// disk and memory may disagree, and further blind mutations are
	// refused until Reconcile proves the durable document reads back.
	uncertain error
	state     fileState
}

type fileState struct {
	Servers []Server `json:"servers"`
	Peers   []Peer   `json:"peers"`
}

// clone builds an independent next-state copy: mutation methods stage
// their changes there and only a successful durable commit publishes
// it to the in-memory state, so an uncertain commit can never leave
// memory claiming a write the disk may not have.
func (s fileState) clone() fileState {
	servers := make([]Server, len(s.Servers))
	copy(servers, s.Servers)
	peers := make([]Peer, len(s.Peers))
	copy(peers, s.Peers)
	return fileState{Servers: servers, Peers: peers}
}

// OpenFileCatalog prepares the durable catalog rooted at dir.
// The file is created with 0600 permissions on first write
// and the parent directory is fsync-ed to make the catalog
// recoverable after a crash. A corrupt or missing file is
// treated as empty (the contract permits zero committed
// records) and never returns a synthetic success envelope.
func OpenFileCatalog(dir string) (*FileCatalog, error) {
	if dir == "" {
		return nil, errors.New("wireguard catalog: directory required")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("wireguard catalog: mkdir: %w", err)
	}
	path := filepath.Join(dir, "catalog.json")
	c := &FileCatalog{dir: dir, path: path}
	if err := c.reload(); err != nil {
		return nil, err
	}
	return c, nil
}

func (c *FileCatalog) reload() error {
	data, err := os.ReadFile(c.path)
	if errors.Is(err, os.ErrNotExist) {
		c.state = fileState{}
		return nil
	}
	if err != nil {
		return fmt.Errorf("wireguard catalog: read: %w", err)
	}
	if len(data) == 0 {
		c.state = fileState{}
		return nil
	}
	var st fileState
	if err := json.Unmarshal(data, &st); err != nil {
		// A corrupt catalog is the contract-correct
		// "honest unavailable" surface, not a
		// permissive-empty reset. The reload caller
		// decides whether to retry or refuse; we
		// surface the corruption verbatim.
		return fmt.Errorf("wireguard catalog: corrupt json: %w", err)
	}
	// Older records embedded initial peers in the server. Normalize into
	// the authoritative peer collection; explicit later peer records win.
	for i := range st.Servers {
		for _, peer := range st.Servers[i].Peers {
			found := false
			for _, current := range st.Peers {
				if current.ID == peer.ID {
					found = true
					break
				}
			}
			if !found {
				st.Peers = append(st.Peers, peer)
			}
		}
		st.Servers[i].Peers = nil
	}
	c.state = st
	return nil
}

// catalogWrite is the durable-write seam (injectable I/O faults for
// the unit regressions; production always uses privatefile.Write).
var catalogWrite = privatefile.Write

// commit serialises the current state to the catalog file through the
// canonical privatefile contract: tmp + fsync + atomic rename, with an
// unconfirmable parent-directory sync surfaced as persist.ErrUncertain
// instead of a silent success (UR-005). An uncertain commit leaves the
// in-memory state untouched and latches the catalog: further mutations
// are refused until Reconcile proves the durable document reads back.
func (c *FileCatalog) commit(state fileState) error {
	if c.uncertain != nil {
		return fmt.Errorf("wireguard catalog: previous durable outcome is uncertain; reconcile before further mutations: %w", c.uncertain)
	}
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return fmt.Errorf("wireguard catalog: encode: %w", err)
	}
	if err := catalogWrite(c.path, data, 64<<10); err != nil {
		if errors.Is(err, persist.ErrUncertain) {
			c.uncertain = err
		}
		return err
	}
	c.state = state
	return nil
}

// Uncertain reports the latched commit uncertainty, if any.
func (c *FileCatalog) Uncertain() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.uncertain
}

// Reconcile proves the durable catalog reads back and clears the
// uncertainty latch.
func (c *FileCatalog) Reconcile() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.reload(); err != nil {
		return fmt.Errorf("wireguard catalog: reconcile failed: %w", err)
	}
	c.uncertain = nil
	return nil
}

// UpsertServer / RemoveServer / UpsertPeer / RemovePeer are
// the canonical CatalogPersistence methods. They all share
// the same lock + durable write path.
func (c *FileCatalog) UpsertServer(_ context.Context, server Server) error {
	if server.ID == "" {
		return errors.New("server id required")
	}
	if server.CreatedAt.IsZero() {
		server.CreatedAt = time.Now().UTC()
	}
	server.UpdatedAt = time.Now().UTC()
	c.mu.Lock()
	defer c.mu.Unlock()
	next := c.state.clone()
	peers := make([]Peer, 0, len(next.Peers)+len(server.Peers))
	for _, peer := range next.Peers {
		if peer.ServerID != server.ID {
			peers = append(peers, peer)
		}
	}
	next.Peers = append(peers, server.Peers...)
	server.Peers = nil
	found := false
	for i, existing := range next.Servers {
		if existing.ID == server.ID {
			next.Servers[i] = server
			found = true
			break
		}
	}
	if !found {
		next.Servers = append(next.Servers, server)
	}
	return c.commit(next)
}

func (c *FileCatalog) RemoveServer(_ context.Context, id string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	next := c.state.clone()
	filtered := make([]Server, 0, len(next.Servers))
	removed := false
	for _, existing := range next.Servers {
		if existing.ID == id {
			removed = true
			continue
		}
		filtered = append(filtered, existing)
	}
	if !removed {
		return ErrServerNotFound
	}
	next.Servers = filtered
	// Cascade remove peers that reference the deleted
	// server; a peer without a parent is a catalog
	// invariant violation.
	pruned := make([]Peer, 0, len(next.Peers))
	for _, p := range next.Peers {
		if p.ServerID != id {
			pruned = append(pruned, p)
		}
	}
	next.Peers = pruned
	return c.commit(next)
}

func (c *FileCatalog) UpsertPeer(_ context.Context, peer Peer) error {
	if peer.ID == "" || peer.ServerID == "" {
		return errors.New("peer id and serverId required")
	}
	if peer.CreatedAt.IsZero() {
		peer.CreatedAt = time.Now().UTC()
	}
	peer.UpdatedAt = time.Now().UTC()
	c.mu.Lock()
	defer c.mu.Unlock()
	next := c.state.clone()
	found := false
	for i, existing := range next.Peers {
		if existing.ID == peer.ID {
			next.Peers[i] = peer
			found = true
			break
		}
	}
	if !found {
		next.Peers = append(next.Peers, peer)
	}
	return c.commit(next)
}

func (c *FileCatalog) RemovePeer(_ context.Context, id string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	next := c.state.clone()
	filtered := make([]Peer, 0, len(next.Peers))
	removed := false
	for _, existing := range next.Peers {
		if existing.ID == id {
			removed = true
			continue
		}
		filtered = append(filtered, existing)
	}
	if !removed {
		return ErrPeerNotFound
	}
	next.Peers = filtered
	return c.commit(next)
}

func (c *FileCatalog) Server(_ context.Context, id string) (Server, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, existing := range c.state.Servers {
		if existing.ID == id {
			return existing, nil
		}
	}
	return Server{}, ErrServerNotFound
}

func (c *FileCatalog) Peer(_ context.Context, id string) (Peer, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, existing := range c.state.Peers {
		if existing.ID == id {
			return existing, nil
		}
	}
	return Peer{}, ErrPeerNotFound
}

// ListServers / ListPeers return deterministic orderings
// (by ID) so the lister produces a stable snapshot ID and
// consistent pagination across calls.
func (c *FileCatalog) ListServers(_ context.Context) ([]Server, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]Server, len(c.state.Servers))
	copy(out, c.state.Servers)
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (c *FileCatalog) ListPeers(_ context.Context, serverID string) ([]Peer, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]Peer, 0, len(c.state.Peers))
	for _, p := range c.state.Peers {
		if serverID == "" || p.ServerID == serverID {
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}
