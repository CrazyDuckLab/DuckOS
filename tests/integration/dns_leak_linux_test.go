//go:build linux

package integration

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/network"
)

// TestRealLinuxDNSLeakProtectionInNetns proves the DNS leak
// protection data plane on real kernel paths, not just the
// rendered rule text. Three namespaces form a LAN→router→WAN
// chain: a client, the router (which runs the leak protection
// ruleset the renderer emits) and a WAN stand-in hosting the
// "external resolver" on :53 and a DoT listener on :853.
//
// Before the policy installs, a client datagram to the external
// resolver arrives there (the observed leak). After the policy
// installs, the same datagram lands on the router's own
// listener and the WAN stand-in stays silent, and a TCP/853
// connection through the router is refused. Everything runs in
// disposable namespaces; the host's management interface is
// never touched.
func TestRealLinuxDNSLeakProtectionInNetns(t *testing.T) {
	if _, err := os.Stat("/usr/sbin/nft"); err != nil {
		t.Skip("nftables not available on this host")
	}
	if _, err := os.Stat("/usr/bin/nc"); err != nil {
		t.Skip("netcat not available on this host")
	}
	nsClient, nsRouter, nsWAN := "duckos-dns-client", "duckos-dns-router", "duckos-dns-wan"
	markerDir := t.TempDir()
	routerMarker := filepath.Join(markerDir, "router-53")
	leakMarker := filepath.Join(markerDir, "leak-53")
	withNetnsChain(t, nsClient, nsRouter, nsWAN, func() {
		startUDPListener(t, nsRouter, "10.99.20.1", 53, routerMarker)
		startUDPListener(t, nsWAN, "10.99.21.2", 53, leakMarker)
		startTCPListener(t, nsWAN, "10.99.21.2", 853)
		time.Sleep(300 * time.Millisecond)

		// Baseline: the datagram to the external resolver crosses
		// the router and arrives there. This is exactly the leak
		// the policy forbids.
		sendUDPFrom(t, nsClient, "10.99.21.2", 53, "leak-probe-before")
		waitForMarker(t, leakMarker, "leak probe before the rule")
		leakBaseline := markerSize(leakMarker)

		// Install the leak protection the renderer emits: LAN
		// resolver traffic redirects to this router in the
		// prerouting NAT chain (input-hook NAT redirects are not
		// supported), and forwarded DoT drops in the forward chain.
		// Exercise the production renderer, including the broad LAN→WAN
		// accept that previously shadowed the appended DoT refusal.
		config := network.Config{Version: 1, Interfaces: []network.Interface{
			{ID: "inside", Name: "duckos-dns-v1", Role: "lan", Kind: "physical", MTU: 1500, Addresses: []string{"10.99.20.1/30"}, DHCPClient: "none", Management: true},
			{ID: "uplink", Name: "duckos-dns-v2", Role: "wan", Kind: "physical", MTU: 1500, Addresses: []string{"10.99.21.1/30"}, DHCPClient: "none"},
		}, DNS: network.DNS{Upstreams: []string{"10.99.21.2"}, LeakProtection: &network.LeakProtection{Mode: network.LeakProtectionRedirect}},
			Firewall: network.Firewall{Rules: []network.Rule{{ID: "internet", From: "inside", To: "uplink", Protocol: "any", Action: "accept"}}}}
		program, err := network.Render(config)
		if err != nil {
			t.Fatal(err)
		}
		install := exec.Command("ip", "netns", "exec", nsRouter, "/usr/sbin/nft", "-f", "-")
		install.Stdin = strings.NewReader(program.NFTables)
		if out, err := install.CombinedOutput(); err != nil {
			t.Fatalf("production firewall: %v: %s", err, out)
		}
		got := runIn(t, nsRouter, "/usr/sbin/nft", "list", "ruleset")
		if !strings.Contains(got, "th dport 53 redirect") || !strings.Contains(got, "tcp dport 853 drop") {
			t.Fatalf("leak protection rules not in ruleset: %s", got)
		}

		// The same datagram now lands on the router's own resolver
		// and the WAN stand-in stays silent.
		sendUDPFrom(t, nsClient, "10.99.21.2", 53, "leak-probe-after")
		waitForMarker(t, routerMarker, "redirected probe")
		if leaked := markerSize(leakMarker); leaked != leakBaseline {
			t.Fatalf("external resolver received traffic under redirect policy (%d -> %d bytes)", leakBaseline, leaked)
		}

		// DoT: a forwarded TCP connection to :853 must die.
		if tcpConnectOK(t, nsClient, "10.99.21.2", 853) {
			t.Fatal("tcp/853 connect succeeded under the DoT drop rule")
		}
	})
}

// withNetnsChain builds a disposable client→router→WAN namespace
// chain on dedicated veth pairs. The nested-withNetnsPair shape is
// avoided deliberately: the pair helper installs default routes on
// both ends, and a second default route on the shared router
// namespace would collide. Routes are explicit instead: the client
// defaults through the router, the router forwards by connected
// routes, the WAN stand-in needs nothing.
func withNetnsChain(t *testing.T, nsClient, nsRouter, nsWAN string, fn func()) {
	t.Helper()
	requireDisposableNetwork(t)
	if _, err := exec.LookPath("ip"); err != nil {
		t.Skip("ip(8) is not available")
	}
	if os.Getuid() != 0 {
		t.Skip("namespace tests require the verified rootless isolation runner")
	}
	for _, ns := range []string{nsClient, nsRouter, nsWAN} {
		_ = exec.Command("ip", "netns", "del", ns).Run()
		t.Cleanup(func() {
			_ = exec.Command("ip", "netns", "del", ns).Run()
			_ = exec.Command("rm", "-rf", "/etc/netns/"+ns).Run()
		})
		cmd := exec.Command("ip", "netns", "add", ns)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("ip netns add %s: %v (%s)", ns, err, out)
		}
	}
	for _, pair := range []string{"duckos-dns-v0", "duckos-dns-v2"} {
		_ = exec.Command("ip", "link", "del", pair).Run()
	}
	t.Cleanup(func() {
		_ = exec.Command("ip", "link", "del", "duckos-dns-v0").Run()
		_ = exec.Command("ip", "link", "del", "duckos-dns-v2").Run()
	})
	for _, spec := range []struct{ left, right string }{
		{"duckos-dns-v0", "duckos-dns-v1"},
		{"duckos-dns-v2", "duckos-dns-v3"},
	} {
		cmd := exec.Command("ip", "link", "add", spec.left, "type", "veth", "peer", "name", spec.right)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("veth pair add: %v (%s)", err, out)
		}
	}
	for _, move := range []struct{ ifname, ns string }{
		{"duckos-dns-v0", nsClient}, {"duckos-dns-v1", nsRouter},
		{"duckos-dns-v2", nsRouter}, {"duckos-dns-v3", nsWAN},
	} {
		cmd := exec.Command("ip", "link", "set", move.ifname, "netns", move.ns)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("move %s into %s: %v (%s)", move.ifname, move.ns, err, out)
		}
	}
	for _, ns := range []string{nsClient, nsRouter, nsWAN} {
		mustRunIn(t, ns, "ip", "link", "set", "lo", "up")
	}
	mustRunIn(t, nsClient, "ip", "addr", "add", "10.99.20.2/30", "dev", "duckos-dns-v0")
	mustRunIn(t, nsRouter, "ip", "addr", "add", "10.99.20.1/30", "dev", "duckos-dns-v1")
	mustRunIn(t, nsRouter, "ip", "addr", "add", "10.99.21.1/30", "dev", "duckos-dns-v2")
	mustRunIn(t, nsWAN, "ip", "addr", "add", "10.99.21.2/30", "dev", "duckos-dns-v3")
	for _, spec := range []struct{ ns, ifname string }{
		{nsClient, "duckos-dns-v0"}, {nsRouter, "duckos-dns-v1"},
		{nsRouter, "duckos-dns-v2"}, {nsWAN, "duckos-dns-v3"},
	} {
		mustRunIn(t, spec.ns, "ip", "link", "set", spec.ifname, "up")
	}
	mustRunIn(t, nsClient, "ip", "route", "add", "default", "via", "10.99.20.1", "dev", "duckos-dns-v0")
	mustRunIn(t, nsWAN, "ip", "route", "add", "default", "via", "10.99.21.1", "dev", "duckos-dns-v3")
	mustRunIn(t, nsRouter, "sh", "-c", "echo 1 > /proc/sys/net/ipv4/ip_forward")
	fn()
}

func startUDPListener(t *testing.T, ns, bindAddr string, port int, marker string) {
	t.Helper()
	mustRunIn(t, ns, "sh", "-c",
		fmt.Sprintf("nohup timeout 20 nc -l -u -s %s -p %d > %s 2>/dev/null &", bindAddr, port, marker))
}

func startTCPListener(t *testing.T, ns, bindAddr string, port int) {
	t.Helper()
	mustRunIn(t, ns, "sh", "-c",
		fmt.Sprintf("nohup timeout 20 nc -l -s %s -p %d >/dev/null 2>&1 &", bindAddr, port))
}

// sendUDPFrom fires one datagram. nc -u exits non-zero when no
// reply arrives, which is the expected case against a silent
// listener, so the exit status is deliberately tolerated; the
// marker files are the evidence, not the send's exit status.
func sendUDPFrom(t *testing.T, ns, dest string, port int, payload string) {
	t.Helper()
	runIn(t, ns, "sh", "-c", fmt.Sprintf("echo -n %s | nc -u -w 1 %s %d || true", payload, dest, port))
}

func waitForMarker(t *testing.T, marker, what string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if markerSize(marker) > 0 {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("%s never arrived (marker %s empty)", what, marker)
}

func markerSize(path string) int64 {
	info, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return info.Size()
}

func tcpConnectOK(t *testing.T, ns, dest string, port int) bool {
	out := runIn(t, ns, "sh", "-c",
		fmt.Sprintf("nc -z -w 2 %s %d >/dev/null 2>&1; echo $?", dest, port))
	return strings.TrimSpace(out) == "0"
}
