package wireguard

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/netip"
	"os"
	"sort"
	"strings"
	"time"
)

// KeyResolver is the narrow contract the kernel adapter uses to
// resolve secret bytes for a Server or Peer. Implementations must
// honour context cancellation and never return a stale key after a
// rotation or revoke.
type KeyResolver interface {
	Resolve(ctx context.Context, ref KeyRef) ([]byte, error)
}

// errPreflightRefusal marks an adapter refusal that happened BEFORE any
// kernel effect: wiring checks, the server lookup, the peer-list read,
// the merged-set validation, the key resolve. The staged intent that
// preceded such a refusal is not recovery evidence — the operation
// provably never started — so the orchestrator clears the journal.
// Keeping it bricked the whole WG surface: every later mutation was
// refused with ErrIntentPending until a restart (live witness: the F-16
// duplicate-key refusal on A left pending.json staged and the delete
// path returned "an earlier intent is still pending").
var errPreflightRefusal = errors.New("wireguard preflight refusal")

// preflightRefusal wraps an error without changing its message; the
// errors.Is chain carries the sentinel for the orchestrator.
type preflightRefusal struct{ err error }

func (e *preflightRefusal) Error() string { return e.err.Error() }
func (e *preflightRefusal) Unwrap() error { return e.err }
func (e *preflightRefusal) Is(target error) bool {
	return target == errPreflightRefusal
}

// preflight marks an error as a pre-kernel-effect refusal.
func preflight(err error) error {
	if err == nil {
		return nil
	}
	return &preflightRefusal{err}
}

// KernelAdapter owns the lifetime of a WireGuard tunnel. It is the
// only object that mutates the kernel via the bounded wg/auditd
// bridges. The adapter never holds private key bytes between calls;
// every operation pulls the key from the resolver, applies it, and
// clears its in-memory copy.
type KernelAdapter struct {
	Resolver      KeyResolver
	Runner        Runner
	Files         Filesystem
	InterfaceAddr string
	// Catalog is the narrow lookup the adapter uses to
	// resolve the parent Server and the current peer
	// set when a single-peer Apply/Remove is in flight.
	// The Catalog is the only durable source of truth;
	// the kernel is best-effort.
	Catalog catalogLookup
	// Typer is the bounded, typed bridge to the
	// duck-wg-launcher privileged service. When set,
	// ApplyLauncher is the canonical production path:
	// every DuckOS WG operation goes through the
	// launcher (CAP_NET_ADMIN only) instead of through
	// Runner (which exec's ip / wg directly and would
	// fail under the agent's empty
	// CapabilityBoundingSet).
	//
	// B-005 (BETA.2). The Runner path is kept for
	// tests that wire a fakeRunner; production wiring
	// must set Typer.
	Typer WGTyper
}

type Runner interface {
	Run(ctx context.Context, args []string) (string, error)
}

// WGTyper is the bounded, typed bridge to the duck-wg-
// launcher privileged service. It is preferred over the
// exec-based Runner in production because:
//
//   - the agent runs with CapabilityBoundingSet= empty
//     and NoNewPrivileges=yes, so an exec-based Runner
//     cannot reach /sbin/ip or /usr/bin/wg;
//   - the launcher validates canonical interface names,
//     addresses and CIDRs at the protocol layer;
//   - private-key bytes never traverse argv or env (they
//     travel through the launcher-owned secret channel).
//
// B-005 (BETA.2) requirement. Implementations:
//
//   - LauncherClient: production wiring (talks to
//     duck-wg-launcher.sock over a Unix socket).
//   - IPRouteRunner: legacy / tests only — the agent
//     does not wire this in the production path.
//
// KernelAdapter.ApplyServer / ApplyPeer / RemoveServer
// pick WGTyper when it is set and fall back to Runner
// otherwise; the dual interface keeps the existing test
// surface working.
type WGTyper interface {
	LinkAdd(ifname string) error
	LinkDel(ifname string) error
	AddrAdd(ifname, prefix string) error
	AddrDel(ifname, prefix string) error
	LinkUp(ifname string) error
	LinkDown(ifname string) error
	SetConf(ifname string, listenPort int, privateKey []byte, peers []PeerConf) error
}

// RouteTyper is the optional allowedIPs-route surface of
// the WG launcher bridge. The launcher grammar carries
// `ip route add/del/show` under the same ownership
// journal, so routes the tunnel needs (peer AllowedIPs
// beyond the interface's own connected prefix) ride the
// same privileged boundary as every other WG mutation.
// Implementations without the surface (older launchers,
// test fakes) keep working: the type assertion below
// skips route management honestly instead of failing.
type RouteTyper interface {
	RouteAdd(ifname, prefix string) error
	RouteDel(ifname, prefix string) error
	RouteShow(ifname, prefix string) (string, error)
	RouteList(ifname string) ([]string, error)
}

var debugPeerMerge = os.Getenv("DUCKOS_DEBUG_PEER_MERGE") == "1"

// allowedRoutes returns the peer AllowedIP prefixes the host must
// route into the tunnel, de-duplicated, with prefixes covered by the
// interface's own connected routes dropped (the kernel already routes
// the tunnel subnet; the peer's tunnel /32 rides it). The two-VM
// reboot witness (F-6) drove this: boot reconcile restored the
// device+peers but not the client-subnet routes, so remote-subnet
// traffic leaked to the default gateway until the next apply.
func allowedRoutes(server Server) []string {
	covered := make([]netip.Prefix, 0, len(server.Addresses))
	for _, a := range server.Addresses {
		if p, err := netip.ParsePrefix(a); err == nil {
			covered = append(covered, p.Masked())
		}
	}
	seen := map[string]bool{}
	out := []string{}
	for _, peer := range server.Peers {
		for _, ip := range peer.AllowedIPs {
			p, err := netip.ParsePrefix(ip)
			if err != nil {
				continue
			}
			p = p.Masked()
			if seen[p.String()] {
				continue
			}
			inside := false
			for _, c := range covered {
				// A peer prefix inside the tunnel's own connected
				// prefix rides the connected route; anything wider
				// than it (a peer claiming the whole tunnel subnet)
				// is equally covered.
				if (c.Contains(p.Addr()) && c.Bits() <= p.Bits()) || (p.Contains(c.Addr()) && p.Bits() <= c.Bits()) {
					inside = true
					break
				}
			}
			if inside {
				continue
			}
			seen[p.String()] = true
			out = append(out, p.String())
		}
	}
	return out
}

// reconcileRoutes brings the interface's allowedIP routes to the
// desired set: desired prefixes are added (idempotent — a re-apply
// that finds the route on this device is a no-op), and owned routes
// for prefixes no longer covered by any peer are removed, so a peer
// prefix change or peer removal leaves only DuckOS-owned routes
// behind and never touches a foreign route.
func (a *KernelAdapter) reconcileRoutes(ctx context.Context, ifname string, server Server) error {
	rt, ok := a.Typer.(RouteTyper)
	if !ok {
		return nil
	}
	desired := map[string]bool{}
	for _, p := range allowedRoutes(server) {
		desired[p] = true
		// The live readback decides idempotency: a route on this
		// device is a no-op; a route on another device is a conflict
		// to refuse (never hijack); absence installs it.
		live, err := rt.RouteShow(ifname, p)
		if err != nil {
			return fmt.Errorf("wireguard route readback %s: %w", p, err)
		}
		for _, line := range strings.Split(live, "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			if !strings.Contains(line, "dev "+ifname) {
				return fmt.Errorf("wireguard route %s conflicts with an existing route on another device: %s", p, line)
			}
		}
		if err := rt.RouteAdd(ifname, p); err != nil {
			return fmt.Errorf("wireguard route add %s: %w", p, err)
		}
	}
	// Stale routes riding the owned device: kernel truth (`ip route
	// show dev <ifname>`), not a journal — so legacy routes installed
	// before the journal existed converge too. Only this device's
	// routes are considered, so a foreign route is never touched; the
	// removal covers a peer prefix change, a peer removal and an
	// intent rollback alike. Prefixes covered by the interface's own
	// addresses are exempt: the kernel's connected route for the
	// tunnel subnet rides the device and must never be removed
	// (live witness: deleting it blackholed the tunnel's own
	// host-to-host traffic).
	owned, err := rt.RouteList(ifname)
	if err != nil {
		return fmt.Errorf("wireguard owned-route readback: %w", err)
	}
	for _, stale := range owned {
		if desired[stale] || coveredByAddresses(stale, server.Addresses) {
			continue
		}
		if err := rt.RouteDel(ifname, stale); err != nil {
			return fmt.Errorf("wireguard route del %s: %w", stale, err)
		}
	}
	return nil
}

// coveredByAddresses reports whether the prefix is a subnet of (or
// equal to) one of the interface's own address prefixes.
func coveredByAddresses(prefix string, addresses []string) bool {
	p, err := netip.ParsePrefix(prefix)
	if err != nil {
		return false
	}
	p = p.Masked()
	for _, a := range addresses {
		c, err := netip.ParsePrefix(a)
		if err != nil {
			continue
		}
		c = c.Masked()
		if c.Contains(p.Addr()) && c.Bits() <= p.Bits() {
			return true
		}
	}
	return false
}

type Filesystem interface {
	WriteAtomic(ctx context.Context, path string, mode uint32, data []byte) error
	Remove(ctx context.Context, path string) error
}

// ApplyServer writes the new server key, brings the WireGuard
// interface up, applies the listen port, replaces the peer set and
// persists the rendered wg-quick config so the daemon can restore
// the tunnel on reboot. The function never logs key bytes.
//
// B-005 (BETA.2): when a.Typer is set (production wiring), the
// adapter dispatches to ApplyServerLauncher so the kernel operations
// run in duck-wg-launcher with CAP_NET_ADMIN. ApplyServer (the
// Runner-based path) is kept for tests that wire a fakeRunner; the
// production code path goes through the launcher IPC.
func (a *KernelAdapter) ApplyServer(ctx context.Context, server Server) error {
	if a.Typer != nil {
		return a.ApplyServerLauncher(ctx, server)
	}
	if err := server.Validate(); err != nil {
		return preflight(err)
	}
	if a.Resolver == nil {
		return preflight(errors.New("wireguard kernel adapter requires a key resolver"))
	}
	if a.Runner == nil {
		return preflight(errors.New("wireguard kernel adapter requires a runner"))
	}
	if a.Files == nil {
		return preflight(errors.New("wireguard kernel adapter requires a filesystem"))
	}
	priv, err := a.Resolver.Resolve(ctx, server.PrivateKeyRef)
	if err != nil {
		return preflight(fmt.Errorf("wireguard private key: %w", err))
	}
	defer clearBytes(priv)
	privB64 := base64.StdEncoding.EncodeToString(priv)
	// 1. Create the WireGuard interface if it does not
	//    exist. The link is added via `ip link`, never
	//    by shell wrappers.
	if _, err := a.Runner.Run(ctx, []string{"link", "add", "dev", server.Interface, "type", "wireguard"}); err != nil && !isExists(err) {
		return fmt.Errorf("create wireguard link: %w", err)
	}
	// 2. Apply the listen UDP port + private key. The
	//    `wg set` command takes the private key via
	//    stdin (the adapter passes it through the
	//    __privkey__: marker that the IPRouteRunner
	//    dispatcher rewrites into a stdin payload, so
	//    the secret never appears in argv or ps).
	if _, err := a.Runner.Run(ctx, []string{
		"__wg__", "set", server.Interface,
		"listen-port", fmt.Sprintf("%d", server.ListenPort),
		"private-key", "__privkey__:" + privB64,
	}); err != nil {
		return fmt.Errorf("configure wireguard: %w", err)
	}
	// 3. Replace the peer set in a single transaction: collect existing
	//    peer public keys, add or update the desired set, remove the
	//    obsolete keys.
	current, err := a.Runner.Run(ctx, []string{"__wg__", "show", server.Interface, "peers"})
	if err != nil {
		return fmt.Errorf("enumerate wireguard peers: %w", err)
	}
	currentSet := parsePeerList(current)
	desired := map[string]Peer{}
	for _, p := range server.Peers {
		if !p.Enabled {
			continue
		}
		desired[p.PublicKey] = p
	}
	for pubKey, peer := range desired {
		args := []string{"__wg__", "set", server.Interface, "peer", pubKey}
		if peer.PresharedKeyRef != nil {
			psk, err := a.Resolver.Resolve(ctx, *peer.PresharedKeyRef)
			if err != nil {
				return fmt.Errorf("wireguard preshared key: %w", err)
			}
			defer clearBytes(psk)
			pskB64 := base64.StdEncoding.EncodeToString(psk)
			args = append(args, "preshared-key", "__psk__:"+pskB64)
		}
		args = append(args, "allowed-ips", strings.Join(peer.AllowedIPs, ","))
		if peer.PersistentKeepalive > 0 {
			args = append(args, "persistent-keepalive", fmt.Sprintf("%d", peer.PersistentKeepalive))
		}
		if endpoint, ok := splitEndpointOrEmpty(peer.Endpoint); ok {
			args = append(args, "endpoint", endpoint)
		}
		if _, err := a.Runner.Run(ctx, args); err != nil {
			return fmt.Errorf("apply wireguard peer %s: %w", pubKey, err)
		}
	}
	// Remove peers that are no longer in the desired set.
	for pubKey := range currentSet {
		if _, ok := desired[pubKey]; ok {
			continue
		}
		if _, err := a.Runner.Run(ctx, []string{"__wg__", "set", server.Interface, "peer", pubKey, "remove"}); err != nil {
			return fmt.Errorf("remove wireguard peer %s: %w", pubKey, err)
		}
	}
	// 4. Persist the rendered configuration so the next boot can
	//    recreate the tunnel without re-applying the key from the vault.
	rendered := ExportServerConfig(server, server.Peers)
	path := "/etc/wireguard/" + server.Interface + ".conf"
	if err := a.Files.WriteAtomic(ctx, path, 0o600, []byte(rendered)); err != nil {
		return fmt.Errorf("persist wireguard config: %w", err)
	}
	return nil
}

// ApplyPeer adds or updates a single peer on the live
// interface. The server's interface must already exist
// (callers run ApplyServer first). A disabled peer is
// removed from the kernel; an enabled peer is added or
// updated with the supplied AllowedIPs / preshared key /
// endpoint. The function never logs key bytes.
func (a *KernelAdapter) ApplyPeer(ctx context.Context, peer Peer) error {
	if peer.ServerID == "" {
		return preflight(errors.New("wireguard peer requires a server id"))
	}
	if peer.PublicKey == "" {
		return preflight(errors.New("wireguard peer requires a public key"))
	}
	if a.Resolver == nil {
		return preflight(errors.New("wireguard kernel adapter requires a key resolver"))
	}
	if a.Runner == nil {
		return preflight(errors.New("wireguard kernel adapter requires a runner"))
	}
	if a.Files == nil {
		return preflight(errors.New("wireguard kernel adapter requires a filesystem"))
	}
	server, err := a.serverLookup(ctx, peer.ServerID)
	if err != nil {
		return preflight(fmt.Errorf("wireguard server for peer: %w", err))
	}
	// B-011 (BETA.2): when a.Typer is set (production wiring) the agent
	// holds no capabilities, so the Runner-based wg set below would fail
	// with EPERM. The launcher contract is a full WG_SET with
	// replace_peers, so merge the peer delta into the catalog's flat
	// peer list for this server and re-apply the whole setconf through
	// the privileged launcher. A disabled peer is simply omitted from
	// the rendered list, which is the kernel-level remove.
	if a.Typer != nil {
		catalogPeers, err := a.Catalog.ListPeers(ctx, server.ID)
		if err != nil {
			return preflight(fmt.Errorf("wireguard peer list for server: %w", err))
		}
		// Merge by ID with the UPDATE winning: the in-memory catalog
		// can carry the same peer id twice (a pre-fix duplication era
		// or a partial catalog commit — live witness: the merged list
		// carried the old AND the renamed record, so Server.Validate
		// refused the peer's own key as a "duplicate" and every edit
		// bricked the surface). The last occurrence of an id is the
		// operator's latest intent.
		byID := make(map[string]Peer, len(catalogPeers)+1)
		order := make([]string, 0, len(catalogPeers)+1)
		for _, existing := range catalogPeers {
			if _, seen := byID[existing.ID]; !seen {
				order = append(order, existing.ID)
			}
			byID[existing.ID] = existing
		}
		if _, seen := byID[peer.ID]; !seen {
			order = append(order, peer.ID)
		}
		byID[peer.ID] = peer
		peers := make([]Peer, 0, len(order))
		for _, id := range order {
			peers = append(peers, byID[id])
		}
		if debugPeerMerge {
			for _, p := range peers {
				log.Printf("peer-merge: %s id=%s key=%.12s", p.Name, p.ID[:8], p.PublicKey)
			}
		}
		server.Peers = peers
		return a.ApplyServerLauncher(ctx, server)
	}
	if !peer.Enabled {
		// Disabling is implemented as a kernel-level
		// remove. The catalog keeps the peer record
		// so the operator can re-enable it later.
		if _, err := a.Runner.Run(ctx, []string{"__wg__", "set", server.Interface, "peer", peer.PublicKey, "remove"}); err != nil && !isNoPeer(err) {
			return fmt.Errorf("disable wireguard peer: %w", err)
		}
		return a.refreshPersistedConfig(ctx, server)
	}
	args := []string{"__wg__", "set", server.Interface, "peer", peer.PublicKey}
	if peer.PresharedKeyRef != nil {
		psk, err := a.Resolver.Resolve(ctx, *peer.PresharedKeyRef)
		if err != nil {
			return preflight(fmt.Errorf("wireguard preshared key: %w", err))
		}
		defer clearBytes(psk)
		pskB64 := base64.StdEncoding.EncodeToString(psk)
		args = append(args, "preshared-key", "__psk__:"+pskB64)
	}
	args = append(args, "allowed-ips", strings.Join(peer.AllowedIPs, ","))
	if peer.PersistentKeepalive > 0 {
		args = append(args, "persistent-keepalive", fmt.Sprintf("%d", peer.PersistentKeepalive))
	}
	if endpoint, ok := splitEndpointOrEmpty(peer.Endpoint); ok {
		args = append(args, "endpoint", endpoint)
	}
	if _, err := a.Runner.Run(ctx, args); err != nil {
		return fmt.Errorf("apply wireguard peer %s: %w", peer.PublicKey, err)
	}
	return a.refreshPersistedConfig(ctx, server)
}

// RemovePeer removes a single peer from the live
// interface. The catalog is the only durable source of
// truth; the kernel is best-effort.
//
// B-005/BETA.2: with the Typer set (production) the removal goes
// through the launcher as a full server apply of the merged peer set
// MINUS the removed peer — the agent holds no capabilities, so a direct
// \`wg set ... remove\` via the Runner path fails with EPERM (live
// witness: every peer delete staged an intent and left the WG surface
// blocked; RemoveServer already dispatches the same way). The merge
// dedupes by id (see ApplyPeer) and reconcileRoutes removes the
// removed peer's owned allowedIPs routes.
func (a *KernelAdapter) RemovePeer(ctx context.Context, peer Peer) error {
	if peer.ServerID == "" || peer.PublicKey == "" {
		return preflight(errors.New("wireguard peer remove requires server id and public key"))
	}
	if a.Files == nil {
		return preflight(errors.New("wireguard kernel adapter requires a filesystem"))
	}
	server, err := a.serverLookup(ctx, peer.ServerID)
	if err != nil {
		return preflight(fmt.Errorf("wireguard server for peer remove: %w", err))
	}
	if a.Typer != nil {
		catalogPeers, err := a.Catalog.ListPeers(ctx, server.ID)
		if err != nil {
			return preflight(fmt.Errorf("wireguard peer list for server: %w", err))
		}
		// The merged peer set carries the catalog's OTHER peers — the
		// removed peer's kernel record may already be gone (a partial
		// effect before the interruption) and the SetConf is idempotent
		// about it either way.
		peers := make([]Peer, 0, len(catalogPeers))
		for _, existing := range catalogPeers {
			if existing.ID == peer.ID {
				continue
			}
			peers = append(peers, existing)
		}
		server.Peers = peers
		return a.ApplyServerLauncher(ctx, server)
	}
	if a.Runner == nil {
		return errors.New("wireguard kernel adapter requires a runner")
	}
	if _, err := a.Runner.Run(ctx, []string{"__wg__", "set", server.Interface, "peer", peer.PublicKey, "remove"}); err != nil && !isNoPeer(err) {
		return fmt.Errorf("remove wireguard peer: %w", err)
	}
	return a.refreshPersistedConfig(ctx, server)
}

var adapterCatalogReadFailure = errors.New("wireguard undo: catalog read failed")

// RemovePeerForUndo is the recovery-path remove: it tolerates a
// missing target server (the mutation provably had no kernel effect)
// and a missing peer (already absent). The boot recovery uses it to
// clear an interrupted create whose server never existed here.
func (a *KernelAdapter) RemovePeerForUndo(ctx context.Context, peer Peer) error {
	if a.Catalog == nil {
		// The dependency is not wired: the boot recovery refuses the
		// mutation before any effect, so the intent clears safely —
		// the same contract as the absent server below.
		return nil
	}
	if _, err := a.Catalog.Server(ctx, peer.ServerID); err != nil {
		if errors.Is(err, ErrServerNotFound) {
			// Provably absent: the original mutation had no kernel
			// effect (the serverLookup refuses before any mutation).
			return nil
		}
		// A read failure, decode failure or unavailable storage is
		// UNKNOWN state — the undo must fail and the intent stay
		// staged (recovery-required) until the operator resolves the
		// cause (live audit: TestAuditUndoPreservesCatalogReadError).
		return fmt.Errorf("%w: catalog read for %s failed: %w", adapterCatalogReadFailure, peer.ServerID, err)
	}
	return a.RemovePeer(ctx, peer)
}

// serverLookup is the narrow contract the adapter uses to
// resolve a Server record. The Catalog implementation is
// the production source; tests inject a fake.
type catalogLookup interface {
	Server(ctx context.Context, id string) (Server, error)
	ListPeers(ctx context.Context, serverID string) ([]Peer, error)
}

func (a *KernelAdapter) serverLookup(ctx context.Context, serverID string) (Server, error) {
	if a.Catalog == nil {
		return Server{}, errors.New("wireguard kernel adapter requires a catalog")
	}
	return a.Catalog.Server(ctx, serverID)
}

// refreshPersistedConfig rewrites the rendered wg-quick
// file from the catalog state so the next boot restores
// the exact peer set the kernel currently has.
func (a *KernelAdapter) refreshPersistedConfig(ctx context.Context, server Server) error {
	peers, err := a.Catalog.ListPeers(ctx, server.ID)
	if err != nil {
		return fmt.Errorf("list peers for persist: %w", err)
	}
	rendered := ExportServerConfig(server, peers)
	path := "/etc/wireguard/" + server.Interface + ".conf"
	if err := a.Files.WriteAtomic(ctx, path, 0o600, []byte(rendered)); err != nil {
		return fmt.Errorf("persist wireguard config: %w", err)
	}
	return nil
}

// RemoveServer tears down the WireGuard interface and removes the
// persisted configuration.
//
// B-005 (BETA.2): when a.Typer is set (production wiring), the
// adapter dispatches to RemoveServerLauncher so the kernel operation
// runs in duck-wg-launcher with CAP_NET_ADMIN.
func (a *KernelAdapter) RemoveServer(ctx context.Context, server Server) error {
	if a.Typer != nil {
		return a.RemoveServerLauncher(ctx, server)
	}
	if a.Runner == nil || a.Files == nil {
		return errors.New("wireguard kernel adapter requires runner and filesystem")
	}
	if _, err := a.Runner.Run(ctx, []string{"link", "del", "dev", server.Interface}); err != nil && !isNoDevice(err) {
		return fmt.Errorf("remove wireguard link: %w", err)
	}
	path := "/etc/wireguard/" + server.Interface + ".conf"
	if err := a.Files.Remove(ctx, path); err != nil {
		return fmt.Errorf("remove wireguard config: %w", err)
	}
	return nil
}

// ApplyServerLauncher is the B-005 (BETA.2) production
// path for WireGuard kernel operations. It drives the
// duck-wg-launcher privileged service through the
// WGTyper interface; the agent itself has no
// capabilities and never reaches /sbin/ip or
// /usr/bin/wg.
//
// Behaviour:
//   - AddrAdd / LinkAdd use the canonical interface
//     name only.
//   - Private keys travel through the launcher's secret
//     channel; they never appear in argv or env.
//   - The persisted config under /etc/wireguard/<if>.conf
//     is still updated so the next boot can restore the
//     tunnel without re-applying the key from the vault.
//
// ApplyServer (the Runner-based path) is kept for tests
// that wire a fakeRunner. Production wiring MUST set
// a.Typer and call ApplyServerLauncher.
func (a *KernelAdapter) ApplyServerLauncher(ctx context.Context, server Server) error {
	if a.Typer == nil {
		return preflight(errors.New("wireguard launcher path requires a Typer"))
	}
	if a.Resolver == nil {
		return preflight(errors.New("wireguard launcher path requires a key resolver"))
	}
	if a.Files == nil {
		return preflight(errors.New("wireguard launcher path requires a filesystem"))
	}
	if err := server.Validate(); err != nil {
		// Preflight: the merged-set validation happens before any kernel
		// effect, so the orchestrator can clear the staged intent.
		return preflight(err)
	}
	priv, err := a.Resolver.Resolve(ctx, server.PrivateKeyRef)
	if err != nil {
		return preflight(fmt.Errorf("wireguard private key: %w", err))
	}
	defer clearBytes(priv)
	// 1. Bring the link up. The launcher creates the
	//    interface (or refuses with "already exists")
	//    and refuses anything outside the wg-name regex.
	if err := a.Typer.LinkAdd(server.Interface); err != nil && !isExists(err) {
		return fmt.Errorf("create wireguard link: %w", err)
	}
	// 2. Configure the listen port. The launcher will
	//    refuse to bind port 0 on the operator's
	//    behalf.
	for _, addr := range server.Addresses {
		if err := a.Typer.AddrAdd(server.Interface, addr); err != nil && !isExists(err) {
			return fmt.Errorf("add wireguard address %s: %w", addr, err)
		}
	}
	launcherPeers, err := peersForLauncher(server.Peers)
	if err != nil {
		return fmt.Errorf("configure wireguard: %w", err)
	}
	if err := a.Typer.SetConf(server.Interface, server.ListenPort, priv, launcherPeers); err != nil {
		return fmt.Errorf("configure wireguard: %w", err)
	}
	if err := a.Typer.LinkUp(server.Interface); err != nil {
		return fmt.Errorf("raise wireguard link: %w", err)
	}
	// 2b. Route the peer subnets (F-6): the peer AllowedIPs beyond the
	//     tunnel's own connected prefix ride owned routes through the
	//     launcher, so client-subnet traffic reaches the tunnel at
	//     apply time AND at boot reconcile (the reconcile path calls
	//     this same method).
	if err := a.reconcileRoutes(ctx, server.Interface, server); err != nil {
		return err
	}
	// 3. Persist the rendered configuration. Private key
	//    is intentionally omitted from the export (the
	//    diagnostic API never sees it).
	rendered := ExportServerConfig(server, server.Peers)
	path := "/etc/wireguard/" + server.Interface + ".conf"
	if err := a.Files.WriteAtomic(ctx, path, 0o600, []byte(rendered)); err != nil {
		return fmt.Errorf("persist wireguard config: %w", err)
	}
	return nil
}

// RemoveServerLauncher is the launcher-based counterpart
// to RemoveServer. The launcher refuses to delete an
// interface it did not create, so this method works
// only for DuckOS-owned interfaces.
func (a *KernelAdapter) RemoveServerLauncher(ctx context.Context, server Server) error {
	if a.Typer == nil {
		return preflight(errors.New("wireguard launcher path requires a Typer"))
	}
	if a.Files == nil {
		return preflight(errors.New("wireguard launcher path requires a filesystem"))
	}
	if err := a.Typer.LinkDel(server.Interface); err != nil && !isNoDevice(err) {
		return fmt.Errorf("remove wireguard link: %w", err)
	}
	path := "/etc/wireguard/" + server.Interface + ".conf"
	if err := a.Files.Remove(ctx, path); err != nil {
		return fmt.Errorf("remove wireguard config: %w", err)
	}
	return nil
}

// ExportServerConfig renders the server-side wg-quick
// configuration. The public export surface used by the
// diagnostic API emits NO PrivateKey line at all —
// neither a real key, a sentinel, nor a redaction
// placeholder — because the configuration is intended
// for sharing with the peer operator and must be
// private-key-free end to end. The server-side private
// key never leaves the vault; the per-peer private key
// is generated by the client from this redacted
// configuration.
func ExportServerConfig(server Server, peers []Peer) string {
	var b strings.Builder
	b.WriteString("# Generated by DuckOS; do not edit by hand.\n")
	b.WriteString("# Server-side config export; private key is intentionally omitted.\n")
	b.WriteString("[Interface]\n")
	b.WriteString("Address = " + strings.Join(server.Addresses, ", ") + "\n")
	if server.MTU > 0 {
		fmt.Fprintf(&b, "MTU = %d\n", server.MTU)
	}
	b.WriteString("ListenPort = " + fmt.Sprintf("%d", server.ListenPort) + "\n")
	sorted := append([]Peer(nil), peers...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].PublicKey < sorted[j].PublicKey })
	for _, peer := range sorted {
		if !peer.Enabled {
			continue
		}
		b.WriteString("\n[Peer]\n")
		b.WriteString("PublicKey = " + peer.PublicKey + "\n")
		if len(peer.AllowedIPs) > 0 {
			b.WriteString("AllowedIPs = " + strings.Join(peer.AllowedIPs, ", ") + "\n")
		}
		if peer.Endpoint != "" {
			b.WriteString("Endpoint = " + peer.Endpoint + "\n")
		}
		if peer.PersistentKeepalive > 0 {
			fmt.Fprintf(&b, "PersistentKeepalive = %d\n", peer.PersistentKeepalive)
		}
	}
	return b.String()
}

func parsePeerList(out string) map[string]bool {
	set := map[string]bool{}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if _, err := base64.StdEncoding.Strict().DecodeString(line); err == nil && len(line) == 44 {
			set[line] = true
		}
	}
	return set
}

func splitEndpointOrEmpty(s string) (string, bool) {
	idx := strings.LastIndex(s, ":")
	if idx < 1 || idx == len(s)-1 {
		return "", false
	}
	return s, true
}

func isNoPeer(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "no such peer") || strings.Contains(msg, "Unable to access interface")
}

func isExists(err error) bool {
	// Linux iproute2 returns the same RTNETLINK conflict in two
	// wordings depending on the version. We accept both so the
	// launcher path stays portable across older and newer
	// iproute2 builds. The runner abstracts the error type, so
	// we are conservative and treat only the explicit conflict
	// hints as a no-op.
	if err == nil {
		return true
	}
	msg := err.Error()
	// "interface %q already exists" is the duck-wg-launcher
	// ownership-gate wording (the launcher refuses a second
	// LINK_ADD for an interface it still owns and that the
	// kernel still shows): an idempotent reconcile apply must
	// treat it the same way as the raw iproute2 conflicts.
	return strings.Contains(msg, "File exists") ||
		strings.Contains(msg, "Address already assigned") ||
		strings.Contains(msg, "already exists")
}

func isNoDevice(err error) bool {
	if err == nil {
		return true
	}
	return strings.Contains(err.Error(), "Cannot find device") || strings.Contains(err.Error(), "does not exist")
}

func clearBytes(b []byte) {
	for i := range b {
		b[i] = 0
	}
}

// peersForLauncher maps the production Peer list (string
// AllowedIPs) to the launcher's typed PeerConf
// (net/netip.Prefix). Disabled peers are skipped — the
// launcher does not need to know about them because the
// previous ApplyServer already removed them from the
// kernel. Invalid CIDRs are rejected with an error so
// the API can return a typed envelope to the caller.
func peersForLauncher(peers []Peer) ([]PeerConf, error) {
	out := make([]PeerConf, 0, len(peers))
	for _, p := range peers {
		if !p.Enabled {
			continue
		}
		prefixes := make([]netip.Prefix, 0, len(p.AllowedIPs))
		for _, raw := range p.AllowedIPs {
			prefix, err := netip.ParsePrefix(raw)
			if err != nil {
				return nil, fmt.Errorf("peer %s allowed-ip %q: %w", p.PublicKey, raw, err)
			}
			prefixes = append(prefixes, prefix)
		}
		out = append(out, PeerConf{
			PublicKey:           p.PublicKey,
			Endpoint:            p.Endpoint,
			AllowedIPs:          prefixes,
			PersistentKeepalive: p.PersistentKeepalive,
		})
	}
	return out, nil
}

// RecoverySnapshot is the durable recovery evidence the Safe Apply
// controller stores with each transaction. It contains no private
// bytes; the kernel adapter pulls keys from the vault on restore.
type RecoverySnapshot struct {
	Version  int       `json:"version"`
	ServerID string    `json:"serverId"`
	Peers    []Peer    `json:"peers"`
	At       time.Time `json:"at"`
}

// MarshalRecoverySnapshot returns a JSON-encoded recovery evidence for
// the given server. The snapshot contains no private material.
func MarshalRecoverySnapshot(server Server) (json.RawMessage, error) {
	snap := RecoverySnapshot{Version: 1, ServerID: server.ID, Peers: server.Peers, At: server.UpdatedAt}
	raw, err := json.Marshal(snap)
	if err != nil {
		return nil, err
	}
	return raw, nil
}
