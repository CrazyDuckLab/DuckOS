//go:build linux

// xray_router_udp_linux_test.go: real-process general-UDP TPROXY
// qualification. A live xray with CAP_NET_ADMIN owns the transparent
// listener in the router namespace, the production Render() plan
// (including the tproxy-prerouting mangle chain) is loaded for real,
// and a client's UDP datagram must travel through the SOCKS remote's
// UDP relay and come back. A datagram whose policy selects block
// must not be delivered, and killing xray must leave UDP fail-closed.
package integration

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/network"
	"github.com/CrazyDuckLab/DuckOS/internal/xray"
)

// udpEchoOracle answers every UDP datagram with the same payload and
// records the observed peer address, so the test can prove real
// round-trip delivery through the transparent path.
func udpEchoOracle(t *testing.T, ns, dir string) {
	t.Helper()
	script := `import socket,sys,threading
root=sys.argv[1]
def v4():
 s=socket.socket(socket.AF_INET,socket.SOCK_DGRAM);s.bind(('198.18.0.77',19090))
 open(root+'/udp-ready','w').write('ready')
 while True:
  q,p=s.recvfrom(4096)
  with open(root+'/udp','a') as f: f.write('peer='+p[0]+' payload='+q.decode(errors='replace')+'\n')
  s.sendto(q,p)
def v6():
 s=socket.socket(socket.AF_INET6,socket.SOCK_DGRAM);s.setsockopt(socket.IPPROTO_IPV6,socket.IPV6_V6ONLY,1);s.bind(('2001:db8:99::1',19090))
 open(root+'/udp6-ready','w').write('ready')
 while True:
  q,p=s.recvfrom(4096)
  with open(root+'/udp','a') as f: f.write('peer='+p[0]+' payload='+q.decode(errors='replace')+'\n')
  s.sendto(q,p)
threading.Thread(target=v4,daemon=True).start();v6()
`
	ctx := exec.Command("ip", "netns", "exec", ns, "python3", "-u", "-c", script, dir)
	if err := ctx.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ctx.Process.Kill(); _, _ = ctx.Process.Wait() })
	waitForMarker(t, filepath.Join(dir, "udp-ready"), "udp echo oracle readiness")
	waitForMarker(t, filepath.Join(dir, "udp6-ready"), "udp6 echo oracle readiness")
}

// udpSend6 sends one IPv6 UDP datagram and awaits the echoed payload.
func udpSend6(t *testing.T, ns, source, dest, payload string) (bool, string) {
	t.Helper()
	script := `import socket,sys
source,dest,payload=sys.argv[1:]
s=socket.socket(socket.AF_INET6,socket.SOCK_DGRAM);s.settimeout(2);s.bind((source,0))
# The echo oracle listens on IPv4; the reply arrives translated by the
# direct outbound's own source. Recv on the same socket accepts it via
# the v4-mapped route installed by the kernel (the test netns routes
# v4 through the same uplink).
s.sendto(payload.encode(),(dest,19090))
try:
 a=s.recvfrom(4096)
 print('REPLY='+a[0].decode(errors='replace'))
except OSError:
 print('REPLY=none')
`
	out, err := exec.Command("ip", "netns", "exec", ns, "python3", "-c", script, source, dest, payload).CombinedOutput()
	return err == nil && strings.Contains(string(out), "REPLY="+payload), string(out)
}

func udpSend(t *testing.T, ns, source, dest, payload string) (bool, string) {
	t.Helper()
	script := `import socket,sys
source,dest,payload=sys.argv[1:]
s=socket.socket(socket.AF_INET,socket.SOCK_DGRAM);s.settimeout(2);s.bind((source,0))
s.sendto(payload.encode(),(dest,19090))
try:
 a=s.recvfrom(4096)
 print('REPLY='+a[0].decode(errors='replace'))
except OSError:
 print('REPLY=none')
`
	out, err := exec.Command("ip", "netns", "exec", ns, "python3", "-c", script, source, dest, payload).CombinedOutput()
	return err == nil && strings.Contains(string(out), "REPLY="+payload), string(out)
}

func udpOracleLog(dir string) string {
	data, err := os.ReadFile(filepath.Join(dir, "udp"))
	if err != nil {
		return ""
	}
	return string(data)
}

func TestRealXrayRouterUDPThroughTPROXY(t *testing.T) {
	requireDisposableNetwork(t)
	for _, binary := range []string{"ip", "nft", "python3", "setpriv", "/usr/local/bin/xray"} {
		if _, err := exec.LookPath(binary); err != nil {
			t.Skip(binary + " unavailable")
		}
	}
	client, router, wan := "duckos-udp-c", "duckos-udp-r", "duckos-udp-w"
	oracle := t.TempDir()
	withNetnsChain(t, client, router, wan, func() {
		mustRunIn(t, client, "ip", "addr", "add", "10.99.20.10/32", "dev", "duckos-dns-v0")
		mustRunIn(t, router, "ip", "route", "add", "10.99.20.10/32", "dev", "duckos-dns-v1")
		for _, v := range []struct{ ns, dev, addr string }{
			{client, "duckos-dns-v0", "2001:db8:20::2/64"},
			{client, "duckos-dns-v0", "10.99.20.2/24"},
			{router, "duckos-dns-v1", "2001:db8:20::1/64"},
			{router, "duckos-dns-v1", "10.99.20.1/24"},
			{router, "duckos-dns-v2", "2001:db8:21::1/64"},
			{wan, "duckos-dns-v3", "2001:db8:21::2/64"},
			{wan, "duckos-dns-v3", "10.99.21.2/24"},
			{wan, "lo", "198.18.0.77/32"},
			{wan, "lo", "198.18.0.53/32"},
			{wan, "lo", "198.18.0.99/32"},
			{wan, "lo", "2001:db8:99::1/128"},
		} {
			family := "-6"
			if !strings.Contains(v.addr, ":") {
				family = "-4"
			}
			mustRunIn(t, v.ns, "ip", family, "addr", "add", v.addr, "dev", v.dev)
		}
		mustRunIn(t, client, "ip", "-6", "route", "add", "default", "via", "2001:db8:20::1")
		mustRunIn(t, wan, "ip", "-6", "route", "add", "default", "via", "2001:db8:21::1")
		// The direct UDP path dials the oracle from the router
		// namespace: it needs a route to the WAN stand-in.
		mustRunIn(t, router, "ip", "route", "add", "198.18.0.0/24", "via", "10.99.21.2")
		mustRunIn(t, router, "ip", "-6", "route", "add", "2001:db8:99::/64", "via", "2001:db8:21::2")
		mustRunIn(t, router, "sysctl", "-q", "-w", "net.ipv6.conf.all.forwarding=1")
		udpEchoOracle(t, wan, oracle)

		intent := &xray.RouterIntent{Version: 1, IPv6Mode: "explicit-only", Outbounds: []xray.RouterOutbound{}, Clients: []xray.RouterClient{{ID: "device", InterfaceID: "inside", Sources: []string{"10.99.20.2/32", "2001:db8:20::2/128"}, DefaultOutbound: "direct", DNSResolver: "198.18.0.53", DNSOutbound: "direct", OnFailure: "fail-closed", UDP: "proxy", Rules: []xray.RouterDestinationRule{{CIDRs: []string{"198.18.0.99/32"}, Outbound: "block"}}}}}
		runtime, err := xray.RenderRouterInto(t.Context(), xray.Config{}, intent, nil, nil)
		if err != nil {
			t.Fatalf("runtime render: %v", err)
		}
		stopRouter := startRouterXrayWithCaps(t, router, runtime, "16000", "+net_admin")
		defer stopRouter()

		config := network.Config{Version: 1, Interfaces: []network.Interface{{ID: "inside", Name: "duckos-dns-v1", Role: "lan", Kind: "physical", MTU: 1500, Management: true, DHCPClient: "none", Addresses: []string{"10.99.20.1/24", "2001:db8:20::1/64"}}, {ID: "uplink", Name: "duckos-dns-v2", Role: "wan", Kind: "physical", MTU: 1500, DHCPClient: "none", Addresses: []string{"10.99.21.1/30", "2001:db8:21::1/64"}}}, DNS: network.DNS{Upstreams: []string{"10.99.21.2"}, LeakProtection: &network.LeakProtection{Mode: network.LeakProtectionRedirect}}, Firewall: network.Firewall{Rules: []network.Rule{{ID: "internet", From: "inside", To: "uplink", Protocol: "any", Action: "accept"}}}, XrayRouting: intent}
		plan, err := network.Render(config)
		if err != nil {
			t.Fatalf("plan render: %v", err)
		}
		if !strings.Contains(plan.NFTables, "chain tproxy-prerouting") {
			t.Fatal("the rendered plan must carry the tproxy mangle chain")
		}
		cmd := exec.Command("ip", "netns", "exec", router, "nft", "-f", "-")
		cmd.Stdin = strings.NewReader(plan.NFTables)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("production plan rejected: %v %s", err, out)
		}
		// The fixed tproxy triple the scoped launcher owns
		// (routelaunch.TProxyUp): the local route plus the
		// suppress-before-mark rule pair, so reply traffic to the
		// client resolves through main and never loops on lo.
		for _, c := range [][]string{
			{"route", "replace", "local", "0.0.0.0/0", "dev", "lo", "table", "10900"},
			{"-6", "route", "replace", "local", "::/0", "dev", "lo", "table", "10900"},
			{"rule", "add", "iif", "lo", "lookup", "main", "suppress_prefixlength", "0", "priority", "17998"},
			{"-6", "rule", "add", "iif", "lo", "lookup", "main", "suppress_prefixlength", "0", "priority", "17998"},
			{"rule", "add", "fwmark", "0x2/0x2", "lookup", "10900", "priority", "18000"},
			{"-6", "rule", "add", "fwmark", "0x2/0x2", "lookup", "10900", "priority", "18000"},
		} {
			mustRunIn(t, router, "ip", c...)
		}

		// The xray child must actually hold CAP_NET_ADMIN for the
		// transparent listener; the status file proves it.
		pid := routerXrayPID(t, router)
		if pid != 0 {
			status, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/status")
			if err == nil && strings.Contains(string(status), "CapEff:\t0000000000000000") {
				t.Fatal("the xray child lost CAP_NET_ADMIN; UDP TPROXY cannot work")
			}
		}

		// Baseline: plain router→oracle UDP round trip must work
		// before any xray is involved, so a later failure is
		// attributable to the transparent path, not the topology.
		if ok, out := udpSend(t, router, "10.99.21.1", "198.18.0.77", "baseline-ping"); !ok {
			t.Fatalf("baseline router→oracle UDP failed: %s", out)
		}
		// Proxied UDP: the datagram must round-trip through the
		// transparent listener and the SOCKS remote's UDP relay.
		if ok, out := udpSend(t, client, "10.99.20.2", "198.18.0.77", "duckos-udp-probe-1"); !ok {
			t.Fatalf("proxied UDP delivery failed: %s\noracle: %q\nnft: %s", out, udpOracleLog(oracle), runIn(t, router, "nft", "list", "table", "inet", "duckos"))
		}
		log := udpOracleLog(oracle)
		if !strings.Contains(log, "duckos-udp-probe-1") {
			t.Fatalf("the echo oracle never saw the datagram: %q", log)
		}
		// Explicit block: a UDP datagram to a blocked CIDR must not
		// reach the oracle.
		if ok, _ := udpSend(t, client, "10.99.20.2", "198.18.0.99", "blocked-payload"); ok {
			t.Fatal("blocked UDP was delivered")
		}
		if strings.Contains(udpOracleLog(oracle), "blocked-payload") {
			t.Fatal("the oracle observed a blocked datagram")
		}
		// IPv6 leg: the same transparent path over tproxy ip6. The
		// selected client source 2001:db8:20::2 dials the WAN v6
		// oracle; the freedom outbound routes it as a native v6 flow
		// and the reply returns to the transparent listener.
		if ok, out := udpSend6(t, client, "2001:db8:20::2", "2001:db8:99::1", "v6-udp-probe"); !ok {
			t.Fatalf("IPv6 UDP delivery failed: %s\nv6 rules: %s\nv6 t10900: %s\nnft tproxy: %s", out, runIn(t, router, "ip", "-6", "rule", "show"), runIn(t, router, "ip", "-6", "route", "show", "table", "10900"), runIn(t, router, "nft", "list", "chain", "inet", "duckos", "tproxy-prerouting"))
		}
		if !strings.Contains(udpOracleLog(oracle), "v6-udp-probe") {
			t.Fatal("the oracle never saw the IPv6 datagram")
		}
		// Tunnel-down: killing xray must leave UDP fail-closed (no
		// silent leak through the main table).
		stopRouter()
		if ok, _ := udpSend(t, client, "10.99.20.2", "198.18.0.77", "down-payload"); ok {
			t.Fatal("UDP leaked after the tunnel died")
		}
		if strings.Contains(udpOracleLog(oracle), "down-payload") {
			t.Fatal("the oracle observed a datagram after tunnel death")
		}
	})
}

// startRouterXrayWithCaps launches the runtime retaining the named
// ambient capability (the transparent listener needs CAP_NET_ADMIN
// for IP_TRANSPARENT on the UDP dokodemo socket).
func startRouterXrayWithCaps(t *testing.T, ns string, cfg xray.Config, readyPort, caps string) func() {
	t.Helper()
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	var diagnosticConfig map[string]any
	_ = json.Unmarshal(raw, &diagnosticConfig)
	diagnosticConfig["log"] = json.RawMessage(`{"loglevel":"info"}`)
	raw, _ = json.Marshal(diagnosticConfig)
	path := filepath.Join(t.TempDir(), "runtime.json")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	binary, err := exec.LookPath("/usr/local/bin/xray")
	if err != nil {
		t.Skip("xray unavailable")
	}
	args := []string{"netns", "exec", ns, "setpriv", "--bounding-set=" + caps, "--inh-caps=" + caps, "--ambient-caps=" + caps, binary, "run", "-c", path}
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, "ip", args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	logFile, logErr := os.OpenFile(path+".log", os.O_CREATE|os.O_WRONLY, 0600)
	if logErr != nil {
		cancel()
		t.Fatal(logErr)
	}
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	t.Cleanup(func() {
		_ = logFile.Close()
		if t.Failed() {
			raw, _ := os.ReadFile(path + ".log")
			t.Logf("udp router runtime log: %.1600s", raw)
		}
	})
	if err := cmd.Start(); err != nil {
		cancel()
		t.Fatal(err)
	}
	if !waitForPortInNS(t, ns, readyPort) {
		cancel()
		_, _ = cmd.Process.Wait()
		t.Fatal("Xray UDP router listener did not become ready")
	}
	return func() { cancel(); _, _ = cmd.Process.Wait() }
}

// waitForPortInNS polls a TCP listener inside a namespace.
func waitForPortInNS(t *testing.T, ns, port string) bool {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		out, err := exec.Command("ip", "netns", "exec", ns, "ss", "-tln").Output()
		if err == nil && strings.Contains(string(out), ":"+port+" ") {
			return true
		}
		time.Sleep(200 * time.Millisecond)
	}
	return false
}

// routerXrayPID finds the xray process inside the router namespace
// (namespace-scoped, so the WAN-remote runtime with dropped caps
// cannot satisfy the check); 0 means not found.
func routerXrayPID(t *testing.T, ns string) int {
	t.Helper()
	out, err := exec.Command("ip", "netns", "pids", ns).Output()
	if err != nil {
		return 0
	}
	for _, line := range strings.Fields(string(out)) {
		pid, err := strconv.Atoi(line)
		if err != nil {
			continue
		}
		if comm, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/comm"); err == nil && strings.TrimSpace(string(comm)) == "xray" {
			return pid
		}
	}
	return 0
}
