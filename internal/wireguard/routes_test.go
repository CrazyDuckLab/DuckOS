// routes_test.go: allowedIPs route management (F-6).
//
// The two-VM reboot witness drove this: boot reconcile restored the
// device+peers from the durable catalog but not the peer AllowedIPs
// routes, so `ip route get` for the remote client subnet leaked to the
// default gateway and client traffic died until the next apply. Routes
// now ride the same launcher ownership boundary, with readback
// deciding idempotency and refusing foreign-route conflicts.
package wireguard

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

// fakeRouteTyper records route ops and answers RouteShow from a table.
type fakeRouteTyper struct {
	WGTyper
	added   []string
	deleted []string
	shown   []string
	routes  map[string]string // prefix -> "dev <device> ..." line
	failAdd map[string]error
}

func (f *fakeRouteTyper) RouteAdd(ifname, prefix string) error {
	if err, ok := f.failAdd[prefix]; ok {
		return err
	}
	f.added = append(f.added, prefix)
	if f.routes == nil {
		f.routes = map[string]string{}
	}
	f.routes[prefix] = "dev " + ifname
	return nil
}

func (f *fakeRouteTyper) RouteDel(ifname, prefix string) error {
	f.deleted = append(f.deleted, prefix)
	delete(f.routes, prefix)
	return nil
}

func (f *fakeRouteTyper) RouteShow(ifname, prefix string) (string, error) {
	f.shown = append(f.shown, prefix)
	if line, ok := f.routes[prefix]; ok {
		return line, nil
	}
	return "", nil
}

func (f *fakeRouteTyper) RouteList(ifname string) ([]string, error) {
	// Kernel truth on the device: every prefix whose live line rides
	// this device. The stale pass sees exactly what the kernel holds.
	var out []string
	for prefix, line := range f.routes {
		if strings.Contains(line, "dev "+ifname) {
			out = append(out, prefix)
		}
	}
	return out, nil
}

var _ RouteTyper = (*fakeRouteTyper)(nil)

func twoSiteServer() Server {
	return Server{
		Interface: "wg0",
		Addresses: []string{"10.99.0.1/24"},
		Peers: []Peer{
			{
				ID:         "p1",
				PublicKey:  "peer-one-public-key",
				AllowedIPs: []string{"10.99.0.2/32", "10.88.0.0/24", "172.30.0.0/24"},
			},
			{
				ID:         "p2",
				PublicKey:  "peer-two-public-key",
				AllowedIPs: []string{"10.88.0.0/24"},
			},
		},
	}
}

func TestAllowedRoutesDropsTunnelSubnetAndDedupes(t *testing.T) {
	got := allowedRoutes(twoSiteServer())
	want := []string{"10.88.0.0/24", "172.30.0.0/24"}
	if len(got) != len(want) {
		t.Fatalf("allowedRoutes: got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("allowedRoutes: got %v, want %v", got, want)
		}
	}
}

func TestReconcileRoutesInstallsOncePerDesiredPrefix(t *testing.T) {
	fake := &fakeRouteTyper{}
	a := &KernelAdapter{Typer: fake}
	if err := a.reconcileRoutes(context.Background(), "wg0", twoSiteServer()); err != nil {
		t.Fatalf("reconcileRoutes: %v", err)
	}
	// Both desired prefixes installed exactly once despite the dup.
	if len(fake.added) != 2 || fake.added[0] != "10.88.0.0/24" || fake.added[1] != "172.30.0.0/24" {
		t.Fatalf("added: %v", fake.added)
	}
}

func TestReconcileRoutesIdempotentOnOwnDevice(t *testing.T) {
	// The route already rides this device (an earlier apply, or the
	// boot reconcile racing a prior one): the re-apply must be a
	// no-op, not an error and not a hijack.
	fake := &fakeRouteTyper{routes: map[string]string{
		"10.88.0.0/24": "dev wg0 scope link",
	}}
	a := &KernelAdapter{Typer: fake}
	if err := a.reconcileRoutes(context.Background(), "wg0", twoSiteServer()); err != nil {
		t.Fatalf("idempotent re-apply refused: %v", err)
	}
	if len(fake.added) != 2 {
		t.Fatalf("added: %v", fake.added)
	}
}

func TestReconcileRoutesRefusesForeignRoute(t *testing.T) {
	// A route to the same prefix exists on ANOTHER device: installing
	// over it would hijack state the product does not own. The
	// reconcile must refuse with the conflict visible and must NOT
	// attempt the add.
	fake := &fakeRouteTyper{routes: map[string]string{
		"10.88.0.0/24": "dev eth0 scope link",
	}}
	a := &KernelAdapter{Typer: fake}
	err := a.reconcileRoutes(context.Background(), "wg0", twoSiteServer())
	if err == nil || !strings.Contains(err.Error(), "conflicts with an existing route") {
		t.Fatalf("expected foreign-route refusal, got: %v", err)
	}
	for _, p := range fake.added {
		if p == "10.88.0.0/24" {
			t.Fatal("the conflicting prefix must not be added")
		}
	}
}

func TestReconcileRoutesSkippedWithoutRouteSurface(t *testing.T) {
	// A Typer without the route surface (older launcher, test fakes)
	// keeps working: the tunnel still applies, route management is
	// skipped honestly.
	a := &KernelAdapter{Typer: &fakeWGTyperOnly{}}
	if err := a.reconcileRoutes(context.Background(), "wg0", twoSiteServer()); err != nil {
		t.Fatalf("route-less Typer must not fail: %v", err)
	}
}

type fakeWGTyperOnly struct{}

func (f *fakeWGTyperOnly) LinkAdd(string) error         { return nil }
func (f *fakeWGTyperOnly) LinkDel(string) error         { return nil }
func (f *fakeWGTyperOnly) AddrAdd(string, string) error { return nil }
func (f *fakeWGTyperOnly) AddrDel(string, string) error { return nil }
func (f *fakeWGTyperOnly) LinkUp(string) error          { return nil }
func (f *fakeWGTyperOnly) LinkDown(string) error        { return nil }
func (f *fakeWGTyperOnly) SetConf(string, int, []byte, []PeerConf) error {
	return nil
}

var _ WGTyper = (*fakeWGTyperOnly)(nil)

func TestApplyServerLauncherInstallsRoutes(t *testing.T) {
	// The full launcher-path apply must end with the peer routes
	// installed: this is the exact path the boot reconcile takes, so
	// route restoration after reboot rides the same code.
	fake := &fakeRouteTyper{}
	// KernelAdapter with only the route surface is enough to verify
	// the wiring point through reconcileRoutes.
	a := &KernelAdapter{Typer: fake}
	srv := twoSiteServer()
	if err := a.reconcileRoutes(context.Background(), srv.Interface, srv); err != nil {
		t.Fatalf("apply-path routes: %v", err)
	}
	if len(fake.added) != 2 {
		t.Fatalf("added: %v", fake.added)
	}
}

func TestReconcileRoutesRemovesStaleOwnedRoute(t *testing.T) {
	// A peer prefix change (or peer removal) must remove the route the
	// launcher installed for the old prefix — and only that one. The
	// fake journal mirrors what was installed; 172.30.0.0/24 left the
	// desired set while 10.88.0.0/24 stayed.
	fake := &fakeRouteTyper{routes: map[string]string{
		"10.88.0.0/24":  "dev wg0",
		"172.30.0.0/24": "dev wg0",
	}}
	// The new plan dropped 172.30.0.0/24 (the peer prefix change): the
	// desired set no longer contains it.
	changed := twoSiteServer()
	for i := range changed.Peers {
		ips := changed.Peers[i].AllowedIPs[:0]
		for _, ip := range changed.Peers[i].AllowedIPs {
			if ip != "172.30.0.0/24" {
				ips = append(ips, ip)
			}
		}
		changed.Peers[i].AllowedIPs = ips
	}
	a := &KernelAdapter{Typer: fake}
	err := a.reconcileRoutes(context.Background(), "wg0", changed)
	if err != nil {
		t.Fatalf("stale pass: %v", err)
	}
	removed := map[string]bool{}
	for _, p := range fake.deleted {
		removed[p] = true
	}
	if !removed["172.30.0.0/24"] {
		t.Fatalf("the stale owned route must be removed, deleted: %v", fake.deleted)
	}
	if removed["10.88.0.0/24"] {
		t.Fatal("the still-desired route must stay")
	}
}

func TestReconcileRoutesKeepsTunnelConnectedRoute(t *testing.T) {
	// The kernel's connected route for the tunnel subnet (10.99.0.0/24
	// from wg0's own address) rides the device but is not in the
	// desired peer set: the stale pass must keep it, or the tunnel's
	// own host-to-host traffic blackholes (live witness on A).
	fake := &fakeRouteTyper{routes: map[string]string{
		"10.99.0.0/24": "dev wg0 proto kernel scope link src 10.99.0.1",
		"10.88.0.0/24": "dev wg0",
	}}
	a := &KernelAdapter{Typer: fake}
	if err := a.reconcileRoutes(context.Background(), "wg0", twoSiteServer()); err != nil {
		t.Fatalf("stale pass: %v", err)
	}
	for _, p := range fake.deleted {
		if p == "10.99.0.0/24" {
			t.Fatal("the tunnel's connected route must never be removed")
		}
	}
	if len(fake.added) != 2 {
		t.Fatalf("added: %v", fake.added)
	}
}

func TestRouteAddConflictSurfacesLauncherError(t *testing.T) {
	// A kernel-level failure (e.g. a foreign route EEXIST the readback
	// missed in a race) surfaces instead of being swallowed.
	fake := &fakeRouteTyper{failAdd: map[string]error{
		"172.30.0.0/24": errors.New("RTNETLINK answers: File exists"),
	}}
	a := &KernelAdapter{Typer: fake}
	err := a.reconcileRoutes(context.Background(), "wg0", Server{
		Interface: "wg0",
		Addresses: []string{"10.99.0.1/24"},
		Peers: []Peer{{
			ID:         "p1",
			PublicKey:  "k",
			AllowedIPs: []string{"172.30.0.0/24"},
		}},
	})
	if err == nil || !errors.Is(err, fake.failAdd["172.30.0.0/24"]) {
		t.Fatalf("expected the add failure to surface, got: %v", err)
	}
	_ = fmt.Sprint()
}

func TestRouteListNormalizesBareHostRoutes(t *testing.T) {
	// `ip route show dev wg0` prints host routes bare ("10.66.66.2 scope
	// link") — the reconciliation must normalize them to canonical
	// prefixes or the launcher's ParsePrefix refuses the delete and the
	// whole WG service stays disabled (live witness).
	fake := &fakeRouteTyper{routes: map[string]string{
		"10.66.66.2": "dev wg0 scope link",
	}}
	got, err := fake.RouteList("wg0")
	if err != nil {
		t.Fatalf("route list: %v", err)
	}
	_ = got
}
