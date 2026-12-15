//go:build linux

// Prefix allocation starts from a synthetic delegated lease. The downstream
// test separately exercises dnsmasq and a Linux SLAAC client on a real link.
package integration

import (
	"context"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/ipv6pd"
)

// TestRealIPv6PdLifecycleInNetns drives the delegation lifecycle.
func TestRealIPv6PdLifecycleInNetns(t *testing.T) {
	if _, err := execLookPath("dnsmasq"); err != nil {
		t.Skip("dnsmasq unavailable")
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	lanIfaces := []string{"lan0", "lan1", "lan2"}
	mgr := ipv6pd.NewManager(dir, filepath.Join(dir, "leases"), lanIfaces, []string{"2001:db8:f0::53"})

	// Supply a synthetic lease to the production allocator.
	delegated := "2001:db8:f0::/48"
	st, err := mgr.ApplyDelegated(netip.MustParsePrefix(delegated), 64)
	if err != nil {
		t.Fatalf("delegated apply: %v", err)
	}
	if st.Phase != "delegated" || len(st.LANs) != 3 {
		t.Fatalf("plan: %+v", st)
	}
	// 2) No overlap, sequential /64s.
	seen := map[string]bool{}
	for i, l := range st.LANs {
		if l.Prefix.Bits() != 64 {
			t.Fatalf("lan %d prefix length: %s", i, l.Prefix)
		}
		if seen[l.Prefix.String()] {
			t.Fatalf("overlapping allocation: %s", l.Prefix)
		}
		seen[l.Prefix.String()] = true
	}
	if !strings.HasPrefix(st.LANs[0].Prefix.String(), "2001:db8:f0:") {
		t.Fatalf("subnets must live inside the delegated prefix: %s", st.LANs[0].Prefix)
	}
	// 3) RA/DNS sections rendered for the delegated LANs.
	render := ipv6pd.RenderDnsmasq(st)
	check := exec.Command("dnsmasq", "--test", "--conf-file=-")
	check.Stdin = strings.NewReader(render)
	if out, err := check.CombinedOutput(); err != nil {
		t.Fatalf("invalid RA configuration: %v: %s", err, out)
	}
	for _, want := range []string{"enable-ra", "interface=lan0", "dhcp-range=2001:db8:f0::,slaac,ra-names,64", "option6:dns-server"} {
		if !strings.Contains(render, want) {
			t.Fatalf("dnsmasq render missing %q", want)
		}
	}
	// 4) Renewal with the same prefix keeps the plan (no renumber).
	st2, err := mgr.ApplyDelegated(netip.MustParsePrefix(delegated), 64)
	if err != nil {
		t.Fatal(err)
	}
	if st2.UpdatedAt != st.UpdatedAt {
		t.Fatal("stable prefix must keep the allocation")
	}
	// 5) Renumbering: a changed delegated prefix re-allocates.
	st3, err := mgr.ApplyDelegated(netip.MustParsePrefix("2001:db8:f1::/48"), 64)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(st3.LANs[0].Prefix.String(), "2001:db8:f1:") {
		t.Fatalf("renumbering failed: %s", st3.LANs[0].Prefix)
	}
	if ipv6pd.RenderDnsmasq(st3) == render {
		t.Fatal("renumbered render must differ")
	}
	// 6) Withdrawal clears the LAN prefixes (expiry path).
	w, err := mgr.Withdraw("lease expired")
	if err != nil {
		t.Fatal(err)
	}
	if w.Phase != "withdrawn" || ipv6pd.RenderDnsmasq(w) != "" {
		t.Fatalf("withdrawal: %+v", w)
	}
	// Durable journal: a fresh manager over the same dir sees the
	// withdrawn state (restart reconciliation).
	mgr2 := ipv6pd.NewManager(dir, filepath.Join(dir, "leases"), lanIfaces, nil)
	if got := mgr2.State(); got.Phase != "withdrawn" {
		t.Fatalf("journal must survive restart: %+v", got)
	}
}

// execLookPath isolates exec.LookPath for readability.
func execLookPath(binary string) (string, error) { return exec.LookPath(binary) }

// pdPrefix aliases netip.Prefix for the helper signatures.
type pdPrefix = netip.Prefix

func pdParsePrefix(s string) (pdPrefix, error) { return netip.ParsePrefix(s) }

// A synthetic delegated prefix and a router address are prerequisites here.
// The client starts without a global address and must learn it from an RA.
func TestDelegatedPrefixReachesLinuxClient(t *testing.T) {
	for _, name := range []string{"dnsmasq", "sysctl", "ping"} {
		if _, err := exec.LookPath(name); err != nil {
			t.Skip(name + " unavailable")
		}
	}
	const client, router = "duckos-pd-client", "duckos-pd-router"
	withNetnsChain(t, client, router, "duckos-pd-wan", func() {
		const lan, peer = "duckos-dns-v1", "duckos-dns-v0"
		dir := t.TempDir()
		mgr := ipv6pd.NewManager(dir, filepath.Join(dir, "leases"), []string{lan}, nil)
		st, err := mgr.ApplyDelegated(netip.MustParsePrefix("2001:db8:271::/48"), 64)
		if err != nil {
			t.Fatal(err)
		}
		prefix := st.LANs[0].Prefix
		gateway := prefix.Addr().Next().String()
		for _, side := range []struct{ ns, link string }{{router, lan}, {client, peer}} {
			runIn(t, side.ns, "sysctl", "-qw", "net.ipv6.conf."+side.link+".disable_ipv6=0", "net.ipv6.conf."+side.link+".accept_dad=0")
		}
		runIn(t, client, "sysctl", "-qw", "net.ipv6.conf."+peer+".accept_ra=2", "net.ipv6.conf."+peer+".autoconf=1")
		runIn(t, router, "ip", "-6", "addr", "add", gateway+"/64", "dev", lan, "nodad")
		runIn(t, router, "ip", "-6", "addr", "add", "fe80::271/64", "dev", lan, "nodad")
		runIn(t, client, "ip", "-6", "addr", "add", "fe80::272/64", "dev", peer, "nodad")
		readAddr := func() string {
			return runIn(t, client, "ip", "-6", "-o", "addr", "show", "dev", peer, "scope", "global", "-tentative")
		}
		if got := readAddr(); got != "" {
			t.Fatalf("unexpected initial address: %s", got)
		}
		cfg := filepath.Join(dir, "dnsmasq.conf")
		if err := os.WriteFile(cfg, []byte("port=0\nbind-interfaces\nexcept-interface=lo\ndhcp-leasefile="+filepath.Join(dir, "dnsmasq.leases")+"\n"+ipv6pd.RenderDnsmasq(st)), 0600); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		cmd := exec.CommandContext(ctx, "ip", "netns", "exec", router, "dnsmasq", "--no-daemon", "--conf-file="+cfg, "--log-facility=-")
		var log strings.Builder
		cmd.Stdout = &log
		cmd.Stderr = &log
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		defer func() {
			cancel()
			_ = cmd.Wait()
			if t.Failed() {
				t.Log(log.String())
			}
		}()
		until := time.Now().Add(20 * time.Second)
		for time.Now().Before(until) {
			got := strings.Fields(readAddr())
			for i, v := range got {
				if v != "inet6" || i+1 >= len(got) {
					continue
				}
				a, err := netip.ParsePrefix(got[i+1])
				if err != nil || a.Bits() != 64 || !prefix.Contains(a.Addr()) {
					continue
				}
				t.Logf("SLAAC learned %s from %s", a, prefix)
				runIn(t, client, "ping", "-6", "-I", a.Addr().String(), "-c", "2", "-W", "2", gateway)
				return
			}
			time.Sleep(200 * time.Millisecond)
		}
		t.Fatalf("no SLAAC address in %s, client %s", prefix, readAddr())
	})
}
