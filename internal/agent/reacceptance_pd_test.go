// reacceptance_pd_test.go: the independent reacceptance regression
// (RA-001), ported from the auditor's fixture — automatic lease
// delivery must use the canonical downstream source without an
// operator /delegate request — plus the honest edge handling around
// it (last LAN removed, list change under the same prefix, source
// error, empty never fabricated).
package agent

import (
	"net"
	"strings"
	"testing"

	"github.com/CrazyDuckLab/DuckOS/internal/dhcpv6"
	"github.com/CrazyDuckLab/DuckOS/internal/ipv6pd"
)

// The store fixtures use the package-level privateTestDir helper
// (private_directory_test.go): installation-private permissions are
// applied BEFORE the first privatefile access — the plain t.TempDir()
// has been observed to violate the privatefile invariant on the Linux
// lab (RA fixture classification).

func reacceptLease(t *testing.T, svc *Ipv6pdService, cidr string) {
	t.Helper()
	_, prefix, err := net.ParseCIDR(cidr)
	if err != nil {
		t.Fatal(err)
	}
	svc.onLease(dhcpv6.Lease{Prefixes: []net.IPNet{*prefix}})
}

// The auditor's production-composition regression: constructor +
// SetLANs + service.onLease — the automatic lease path, no HTTP
// /delegate request anywhere — must allocate the canonical LANs.
func TestReacceptPDLeaseUsesConfiguredDownstream(t *testing.T) {
	h := NewIpv6pdHost(privateTestDir(t), "", nil, nil)
	h.SetLANs(func() []string { return []string{"lan-a", "lan-b"} })
	service := NewIpv6pdService("uplink-test", h.Manager(), 64)
	reacceptLease(t, service, "2001:db8:1234::/56")
	state := h.Manager().State()
	if state.Phase != "delegated" || len(state.LANs) != 2 {
		t.Fatalf("automatic lease failed to allocate canonical LANs: phase=%s lans=%d error=%s",
			state.Phase, len(state.LANs), state.LastError)
	}
	if state.LANs[0].Iface != "lan-a" || state.LANs[1].Iface != "lan-b" {
		t.Fatalf("positional allocation mismatch: %+v", state.LANs)
	}
}

// Removing the last downstream withdraws the plan honestly: the
// rendered RA/DHCPv6 sections stop; nothing fabricated serves in its
// place.
func TestReacceptPDLastLANRemovedWithdraws(t *testing.T) {
	h := NewIpv6pdHost(privateTestDir(t), "", nil, nil)
	lans := []string{"lan-a", "lan-b"}
	h.SetLANs(func() []string { return lans })
	service := NewIpv6pdService("uplink-test", h.Manager(), 64)
	reacceptLease(t, service, "2001:db8:1234::/56")
	if h.Manager().State().Phase != "delegated" {
		t.Fatal("setup: the lease must delegate first")
	}
	var published []ipv6pd.State
	service.OnPlanChange = func(st ipv6pd.State) { published = append(published, st) }
	h.SetLANs(func() []string { return nil })
	reacceptLease(t, service, "2001:db8:1234::/56")
	st := h.Manager().State()
	if st.Phase != "withdrawn" || !strings.Contains(st.LastError, "no downstream LAN interfaces") {
		t.Fatalf("a depleted downstream set must withdraw, got phase=%s error=%s", st.Phase, st.LastError)
	}
	// The composition hook must have received the withdrawn plan so
	// the runtime downstream stops serving.
	if len(published) != 1 || published[0].Phase != "withdrawn" {
		t.Fatalf("the withdrawal must be published, got %+v", published)
	}
}

// The downstream list changed while the prefix stayed the same: the
// plan must re-allocate onto the new interfaces, not keep serving the
// stale allocation (the old stability check compared only counts).
func TestReacceptPDListChangeReallocatesUnderSamePrefix(t *testing.T) {
	h := NewIpv6pdHost(privateTestDir(t), "", nil, nil)
	lans := []string{"lan-a", "lan-b"}
	h.SetLANs(func() []string { return lans })
	service := NewIpv6pdService("uplink-test", h.Manager(), 64)
	reacceptLease(t, service, "2001:db8:1234::/56")
	first := h.Manager().State()
	if first.Phase != "delegated" || len(first.LANs) != 2 {
		t.Fatalf("setup: phase=%s lans=%d", first.Phase, len(first.LANs))
	}
	// Same count, different interfaces.
	lans[0], lans[1] = "lan-c", "lan-d"
	reacceptLease(t, service, "2001:db8:1234::/56")
	st := h.Manager().State()
	if st.Phase != "delegated" || len(st.LANs) != 2 ||
		st.LANs[0].Iface != "lan-c" || st.LANs[1].Iface != "lan-d" {
		t.Fatalf("the changed list must re-allocate, got %+v (%s)", st.LANs, st.LastError)
	}
}

// A canonical-store read failure is an honest error state — never a
// stale serving plan presented as current, never a fabricated answer.
func TestReacceptPDSourceErrorIsHonest(t *testing.T) {
	h := NewIpv6pdHost(privateTestDir(t), "", nil, nil)
	h.SetLANs(func() []string { return []string{"lan-a"} })
	service := NewIpv6pdService("uplink-test", h.Manager(), 64)
	reacceptLease(t, service, "2001:db8:1234::/56")
	if h.Manager().State().Phase != "delegated" {
		t.Fatal("setup: the lease must delegate first")
	}
	var published []ipv6pd.State
	service.OnPlanChange = func(st ipv6pd.State) { published = append(published, st) }
	// A failed canonical-store read must reach the composition root:
	// the runtime downstream must not silently keep the previous
	// serving configuration while the journal carries an error state.
	h.Manager().SetLANSource(func() ([]string, error) {
		return nil, ipv6pd.ErrSourceUnavailable
	})
	reacceptLease(t, service, "2001:db8:1234::/56")
	st := h.Manager().State()
	if st.Phase != "error" || !strings.Contains(st.LastError, "lan source") {
		t.Fatalf("a failed source read must be an honest error state, got phase=%s error=%s", st.Phase, st.LastError)
	}
	if len(published) != 1 || published[0].Phase != "error" {
		t.Fatalf("the error state must be published, got %+v", published)
	}
}
