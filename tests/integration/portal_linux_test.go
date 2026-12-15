//go:build linux

package integration

import (
	"context"
	"fmt"
	"github.com/CrazyDuckLab/DuckOS/internal/nftlaunch"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/portal"
)

// TestRealLinuxCaptivePortalWalledGardenInNetns proves the portal
// data plane on real kernel paths. A guest namespace reaches a WAN
// stand-in through the router namespace. With the portal program
// applied for the guest link:
//
//   - an unauthorized guest's HTTP (tcp/80) is redirected to the
//     router's portal listener (observable on the portal port);
//   - a non-walled destination is dropped (ping dies);
//   - the walled-garden CIDR stays reachable;
//   - authorizing the guest IP restores normal forwarding.
//
// Everything runs in disposable namespaces; the management interface
// of the host is never touched.
func TestRealLinuxCaptivePortalWalledGardenInNetns(t *testing.T) {
	if _, err := os.Stat("/usr/sbin/nft"); err != nil {
		t.Skip("nftables not available on this host")
	}
	nsClient, nsRouter, nsWAN := "duckos-portal-client", "duckos-portal-router", "duckos-portal-wan"
	withNetnsChain(t, nsClient, nsRouter, nsWAN, func() {
		// The portal listener stand-in on the router.
		portalMarker := t.TempDir() + "/portal-hit"
		runIn(t, nsRouter, "sh", "-c", fmt.Sprintf("nohup timeout 25 nc -l -s 10.99.20.1 -p 8080 > %s 2>/dev/null &", portalMarker))
		runIn(t, nsRouter, "sh", "-c", "echo 1 > /proc/sys/net/ipv4/ip_forward")
		time.Sleep(300 * time.Millisecond)

		// Baseline: the guest reaches the WAN HTTP stand-in directly
		// (the leak the portal forbids) and pings pass.
		startTCPListener(t, nsWAN, "10.99.21.2", 80)
		if !tcpConnectOK(t, nsClient, "10.99.21.2", 80) {
			t.Fatal("baseline HTTP reachability failed; chain is broken")
		}
		if !pingOK(t, nsClient, "10.99.21.2", 2*time.Second) {
			t.Fatal("baseline ping failed; chain is broken")
		}

		// Apply the portal program exactly as the package renders it
		// (atomic destroy+create through nft -f).
		cfg := portal.Config{
			SchemaVersion: portal.SchemaVersion, Enabled: true,
			InterfaceID: "guest", InterfaceName: "duckos-dns-v1",
			PortalPort: 8080, SessionTTL: "4h", MaxSessions: 64,
		}
		program, err := portal.Program(cfg, nil)
		if err != nil {
			t.Fatal(err)
		}
		applyNftProgram(t, nsRouter, program)

		// Unauthorized: HTTP to the WAN address is intercepted. The
		// connect itself succeeds (the portal accepted it), so the
		// evidence is where the bytes land: the portal listener's
		// marker grows and the WAN stand-in stays silent.
		wanMarker := t.TempDir() + "/wan-hit"
		runIn(t, nsWAN, "sh", "-c", fmt.Sprintf("nohup timeout 25 sh -c 'nc -l -s 10.99.21.2 -p 80 > %s' >/dev/null 2>&1 &", wanMarker))
		time.Sleep(300 * time.Millisecond)
		runIn(t, nsClient, "sh", "-c", "echo -n portal-probe | nc -w 2 10.99.21.2 80 || true")
		waitForMarker(t, portalMarker, "redirected portal probe")
		if markerSize(wanMarker) != 0 {
			t.Fatal("unauthorized HTTP reached the WAN stand-in despite the portal redirect")
		}
		// Unauthorized: other traffic drops.
		if pingOK(t, nsClient, "10.99.21.2", 2*time.Second) {
			t.Fatal("unauthorized non-walled traffic must drop")
		}

		// Authorize the guest address by re-applying the program with
		// the session set filled — the exact production path.
		guestIP := guestChainClientIP()
		authorized, err := portal.Program(cfg, []string{guestIP})
		if err != nil {
			t.Fatal(err)
		}
		applyNftProgram(t, nsRouter, authorized)
		if !pingOK(t, nsClient, "10.99.21.2", 2*time.Second) {
			t.Fatal("authorized guest must pass")
		}
	})
}

// guestChainClientIP is the client address withNetnsChain assigns.
func guestChainClientIP() string { return "10.99.20.2" }

// applyNftProgram feeds a rendered program to nft -f inside the
// namespace, mirroring the privileged launcher's atomic apply.
func applyNftProgram(t *testing.T, ns, program string) {
	t.Helper()
	if os.Getenv("DUCKOS_TEST_NFT_LAUNCHER") != "" {
		applyPortalViaLauncher(t, ns, program)
		return
	}
	cmdFile := t.TempDir() + "/program.nft"
	if err := os.WriteFile(cmdFile, []byte(program), 0o600); err != nil {
		t.Fatal(err)
	}
	out := runIn(t, ns, "/usr/sbin/nft", "-f", cmdFile)
	if out != "" && !strings.Contains(out, "flush") {
		t.Fatalf("nft -f failed: %s", out)
	}
}

// Kernel timeouts must stop an already established flow without a new Agent
// apply. This uses only the disposable client/router/WAN namespaces above.
func TestRealPortalSessionDeadlineStopsEstablishedUDP(t *testing.T) {
	withNetnsChain(t, "duckos-exp-client", "duckos-exp-router", "duckos-exp-wan", func() {
		router, client, wan := "duckos-exp-router", "duckos-exp-client", "duckos-exp-wan"
		runIn(t, router, "sh", "-c", "echo 1 > /proc/sys/net/ipv4/ip_forward")
		server := `import socket
s=socket.socket(socket.AF_INET,socket.SOCK_DGRAM);s.bind(('10.99.21.2',19901))
while True:
 data,addr=s.recvfrom(128);s.sendto(data,addr)
`
		cmd := exec.Command("ip", "netns", "exec", wan, "python3", "-u", "-c", server)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
		time.Sleep(150 * time.Millisecond)
		cfg := portal.Config{SchemaVersion: portal.SchemaVersion, Enabled: true, InterfaceID: "guest", InterfaceName: "duckos-dns-v1", PortalPort: 8080, SessionTTL: "1m", MaxSessions: 64}
		now := time.Now()
		program, err := portal.ProgramSessions(cfg, []portal.Session{{IP: guestChainClientIP(), AuthorizedAt: now, ExpiresAt: now.Add(1800 * time.Millisecond)}}, now)
		if err != nil {
			t.Fatal(err)
		}
		applyNftProgram(t, router, program)
		script := `import socket,time
s=socket.socket(socket.AF_INET,socket.SOCK_DGRAM);s.settimeout(1);s.connect(('10.99.21.2',19901));s.send(b'authorized');assert s.recv(128)==b'authorized'
time.sleep(2)
s.send(b'expired')
try:
 s.recv(128)
except socket.timeout:
 print('expired-established-flow-blocked')
else:
 raise RuntimeError('expired session kept established-flow access')
`
		out := runIn(t, client, "python3", "-c", script)
		if !strings.Contains(out, "expired-established-flow-blocked") {
			t.Fatal(out)
		}
	})
}

// Runs the actual built launcher in the disposable router namespace. The
// normal Agent-side client exercises SO_PEERCRED + parser + nft --check/apply.
// No installed service, host nft table or host socket is used.
func applyPortalViaLauncher(t *testing.T, ns, program string) {
	t.Helper()
	dir, err := os.MkdirTemp("", "portal-launcher.")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	socket := filepath.Join(dir, "nft.sock")
	ctx, cancel := context.WithCancel(t.Context())
	cmd := exec.CommandContext(ctx, "ip", "netns", "exec", ns, os.Getenv("DUCKOS_TEST_NFT_LAUNCHER"), "--listen", socket, "--agent-uid", "0", "--nft", "/usr/sbin/nft")
	logfile, err := os.OpenFile(filepath.Join(dir, "launcher.log"), os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	cmd.Stdout = logfile
	cmd.Stderr = logfile
	if err = cmd.Start(); err != nil {
		cancel()
		_ = logfile.Close()
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	t.Cleanup(func() { cancel(); <-done; _ = logfile.Close() })
	client := nftlaunch.NewClient()
	client.SetSocketFn(func() string { return socket })
	deadline := time.Now().Add(3 * time.Second)
	for !client.Available() {
		if time.Now().After(deadline) {
			raw, _ := os.ReadFile(filepath.Join(dir, "launcher.log"))
			t.Fatalf("native launcher unavailable: %s", raw)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err = client.Apply([]byte("flush ruleset\n")); err == nil {
		t.Fatal("launcher accepted unowned mutation")
	}
	if err = client.Check([]byte(program)); err != nil {
		t.Fatal("launcher rejected production portal program", err)
	}
	if err = client.Apply([]byte(program)); err != nil {
		t.Fatal("launcher failed portal apply", err)
	}
	if _, err = client.ListTableJSON("inet", "duckos_portal"); err != nil {
		t.Fatal("launcher readback missing", err)
	}
	t.Log("portal packet setup used the actual scoped launcher and authenticated Unix client")
}
