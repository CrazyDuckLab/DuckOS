package ipv6pd

import (
	"net/netip"
	"os"
	"strings"
	"testing"
)

func TestAllocateSequentialNonOverlapping(t *testing.T) {
	delegated := netip.MustParsePrefix("2001:db8:f0::/48")
	lans, err := Allocate(delegated, 64, []string{"lan2", "lan0", "lan1"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"2001:db8:f0::/64", "2001:db8:f0:1::/64", "2001:db8:f0:2::/64"}
	for i, l := range lans {
		if l.Iface != want[i][:0+len(l.Iface)] && l.Prefix.String() != want[i] {
			t.Fatalf("lan %d: %s %s", i, l.Iface, l.Prefix)
		}
		if l.Prefix.String() != want[i] {
			t.Fatalf("lan %d prefix = %s, want %s", i, l.Prefix, want[i])
		}
	}
}

func TestAllocateRefusesInvalidShapes(t *testing.T) {
	if _, err := Allocate(netip.MustParsePrefix("2001:db8:f0::/64"), 64, []string{"lan0"}); err == nil {
		t.Fatal("delegated /64 cannot derive /64 subnets")
	}
	if _, err := Allocate(netip.MustParsePrefix("2001:db8:f0::/63"), 65, []string{"lan0"}); err == nil {
		t.Fatal("/65 LANs cannot run SLAAC")
	}
	if _, err := Allocate(netip.MustParsePrefix("2001:db8:f0::/60"), 64, []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l", "m", "n", "o", "p", "q"}); err == nil {
		t.Fatal("capacity must be enforced")
	}
}

func TestRenderDnsmasqRAAndDNS(t *testing.T) {
	st := State{SchemaVersion: 1, Phase: "delegated", LANLen: 64, Delegated: "2001:db8:f0::/48",
		LANs:       []LAN{{Iface: "lan0", Prefix: netip.MustParsePrefix("2001:db8:f0::/64")}},
		DNSServers: []string{"2001:db8:f0::53"}}
	out := RenderDnsmasq(st)
	for _, want := range []string{"enable-ra", "interface=lan0", "dhcp-range=2001:db8:f0::,slaac,ra-names,64", "option6:dns-server,2001:db8:f0::53"} {
		if !strings.Contains(out, want) {
			t.Fatalf("render missing %q: %s", want, out)
		}
	}
	if RenderDnsmasq(State{SchemaVersion: 1, Phase: "withdrawn"}) != "" {
		t.Fatal("withdrawn state must render nothing")
	}
}

func TestManagerDelegatedWithdrawLifecycle(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	m := NewManager(dir, "/var/lib/duckos-dnsmasq/leases", []string{"lan0", "lan1"}, []string{"2001:db8:f0::53"})
	st, err := m.ApplyDelegated(netip.MustParsePrefix("2001:db8:f0::/48"), 64)
	if err != nil {
		t.Fatal(err)
	}
	if st.Phase != "delegated" || len(st.LANs) != 2 {
		t.Fatalf("state: %+v", st)
	}
	// Stable prefix reuses the allocation.
	st2, err := m.ApplyDelegated(netip.MustParsePrefix("2001:db8:f0::/48"), 64)
	if err != nil {
		t.Fatal(err)
	}
	if st2.UpdatedAt != st.UpdatedAt {
		t.Fatal("unchanged prefix must keep the existing plan")
	}
	// A changed prefix re-allocates (renumbering).
	st3, err := m.ApplyDelegated(netip.MustParsePrefix("2001:db8:f1::/48"), 64)
	if err != nil {
		t.Fatal(err)
	}
	if st3.LANs[0].Prefix.String() != "2001:db8:f1::/64" {
		t.Fatalf("renumbering: %s", st3.LANs[0].Prefix)
	}
	// Withdrawal clears the LAN prefixes.
	w, err := m.Withdraw("lease expired")
	if err != nil {
		t.Fatal(err)
	}
	if w.Phase != "withdrawn" || RenderDnsmasq(w) != "" {
		t.Fatalf("withdrawn: %+v", w)
	}
}
