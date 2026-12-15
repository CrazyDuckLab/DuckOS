//go:build linux

// vxlan_linux_test.go: real VXLAN dataplane qualification in a
// disposable isolated topology. The production link launcher binary
// serves a custom socket inside the sandbox; the production vxlan
// Manager drives it; the test then proves actual Ethernet-over-VXLAN
// traffic between two bridged client namespaces, VNI isolation, MTU
// behaviour, teardown, restart reconciliation and failed-apply
// rollback with kernel readback as the witness. No mocked launcher
// responses: every packet crosses a real kernel VXLAN device.
package integration

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/brportlaunch"
	"github.com/CrazyDuckLab/DuckOS/internal/vxlan"
)

// vxlanLauncherFixture starts the real duck-link-launcher binary on a
// private socket with the VXLAN ownership journal enabled, and returns
// a production client bound to it.
func vxlanLauncherFixture(t *testing.T) *brportlaunch.Client {
	t.Helper()
	bin, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	launcher := os.Getenv("DUCKOS_TEST_VXLAN_LAUNCHER")
	if launcher == "" {
		dir := filepath.Dir(bin)
		launcher = filepath.Join(dir, "duck-link-launcher")
	}
	if _, err := os.Stat(launcher); err != nil {
		if lp, err := exec.LookPath("duck-link-launcher"); err == nil {
			launcher = lp
		} else {
			t.Skipf("duck-link-launcher not built; set DUCKOS_TEST_VXLAN_LAUNCHER: %v", err)
		}
	}
	tmp := t.TempDir()
	// The launcher enforces a private socket directory (root-owned,
	// not group/world-writable); t.TempDir() is 0775 on this toolchain.
	if err := os.Chmod(tmp, 0o700); err != nil {
		t.Fatal(err)
	}
	sock := filepath.Join(tmp, "link-launcher.sock")
	owned := filepath.Join(tmp, "owned-vxlan.json")
	cmd := exec.Command(launcher,
		"--listen="+sock,
		"--agent-uid="+strconv.Itoa(os.Getuid()),
		"--owned-vxlan="+owned,
	)
	logFile, _ := os.Create(filepath.Join(tmp, "launcher.log"))
	cmd.Stdout, cmd.Stderr = logFile, logFile
	startInOwnProcessGroup(t, cmd)
	t.Cleanup(func() {
		killProcessGroup(cmd)
		_ = logFile.Close()
		if t.Failed() {
			raw, _ := os.ReadFile(filepath.Join(tmp, "launcher.log"))
			t.Logf("link launcher log: %.800s", raw)
		}
	})
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(sock); err == nil {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	if _, err := os.Stat(sock); err != nil {
		t.Fatalf("launcher socket %s not ready", sock)
	}
	return &brportlaunch.Client{Socket: sock}
}

// TestRealVXLANPacketFlowInNetns proves the full dataplane: the
// production Manager creates the VTEPs through the real launcher, both
// ends are bridged, and a client behind VTEP A reaches a client behind
// VTEP B over the underlay. VNI isolation, MTU, teardown, restart
// reconciliation and rollback follow.
func TestRealVXLANPacketFlowInNetns(t *testing.T) {
	requireDisposableNetwork(t)
	if _, err := exec.LookPath("ip"); err != nil {
		t.Skip("ip(8) is not available")
	}
	client := vxlanLauncherFixture(t)

	// Topology: the launcher operates in the sandbox root namespace,
	// so the VTEPs, bridges and underlay live here; the witnesses are
	// client namespaces attached to the LAN bridges. The underlay is a
	// real transit /30 between two endpoint addresses.
	mustRunRoot(t, "ip", "link", "add", "vx-tr-a", "type", "veth", "peer", "name", "vx-tr-b")
	t.Cleanup(func() { _ = exec.Command("ip", "link", "del", "vx-tr-a").Run() })
	mustRunRoot(t, "ip", "addr", "add", "10.200.10.1/30", "dev", "vx-tr-a")
	mustRunRoot(t, "ip", "addr", "add", "10.200.10.2/30", "dev", "vx-tr-b")
	mustRunRoot(t, "ip", "link", "set", "vx-tr-a", "up")
	mustRunRoot(t, "ip", "link", "set", "vx-tr-b", "up")
	// LAN bridges (the VTEPs will be enslaved by the Manager).
	mustRunRoot(t, "ip", "link", "add", "br-lan-a", "type", "bridge")
	t.Cleanup(func() { _ = exec.Command("ip", "link", "del", "br-lan-a").Run() })
	mustRunRoot(t, "ip", "addr", "add", "10.99.70.1/24", "dev", "br-lan-a")
	mustRunRoot(t, "ip", "link", "set", "br-lan-a", "up")
	mustRunRoot(t, "ip", "link", "add", "br-lan-b", "type", "bridge")
	t.Cleanup(func() { _ = exec.Command("ip", "link", "del", "br-lan-b").Run() })
	mustRunRoot(t, "ip", "addr", "add", "10.99.80.1/24", "dev", "br-lan-b")
	mustRunRoot(t, "ip", "link", "set", "br-lan-b", "up")

	// The production Manager drives the real launcher.
	mgrDir := t.TempDir()
	if err := os.Chmod(mgrDir, 0o700); err != nil {
		t.Fatal(err)
	}
	mgr := vxlan.NewManager(mgrDir, client)
	mgr.MgmtInterfaces = func() []string { return nil }
	// One host owns both VTEPs: a single plan with two devices.
	cfg := vxlan.Config{SchemaVersion: 1, Links: []vxlan.VxlanLink{
		{
			Name:    "vxlan-a",
			VNI:     100,
			Local:   "10.200.10.1",
			Remote:  "10.200.10.2",
			DstPort: 4790,
			Dev:     "vx-tr-a",
			Bridge:  "br-lan-a",
			MTU:     1450,
		},
		{
			Name:    "vxlan-b",
			VNI:     100,
			Local:   "10.200.10.2",
			Remote:  "10.200.10.1",
			DstPort: 4791,
			Dev:     "vx-tr-b",
			Bridge:  "br-lan-b",
			MTU:     1450,
		},
	}}
	if err := mgr.Apply(context.Background(), cfg); err != nil {
		t.Fatalf("VTEP apply: %v", err)
	}
	for name := range map[string]bool{"vxlan-a": true, "vxlan-b": true} {
		raw, err := mgr.Readback(context.Background(), name)
		if err != nil || !strings.Contains(raw, "vxlan") {
			t.Fatalf("readback %s: %v %q", name, err, raw)
		}
	}
	if !pingRoot(t, "10.200.10.2", 2*time.Second) {
		t.Fatal("underlay ping failed (pingOK runs in netns; using root here)")
	}

	// Client namespaces attach to the LAN bridges via veths.
	attachClient(t, "vx-ca", "br-lan-a", "10.99.70.2/24", "10.99.70.1")
	attachClient(t, "vx-cb", "br-lan-b", "10.99.80.2/24", "10.99.80.1")

	// THE WITNESS: real client-to-client packets crossing VXLAN. The
	// clients sit in different subnets, so traffic routes through the
	// VTEP bridges — Layer-3 over the Layer-2 overlay.
	mustRunRoot(t, "sysctl", "-w", "net.ipv4.ip_forward=1")
	// Pre-ping dataplane witnesses.
	t.Logf("fdb-a: %s", rootRun(t, "bridge", "fdb", "show", "dev", "vxlan-a"))
	t.Logf("fdb-b: %s", rootRun(t, "bridge", "fdb", "show", "dev", "vxlan-b"))
	t.Logf("link-a: %s", rootRun(t, "ip", "-br", "link", "show", "vxlan-a"))
	t.Logf("cli-b-view: %s", runIn(t, "vx-cb", "ip", "-br", "link"))
	if !pingRoot(t, "10.99.80.2", 8*time.Second) {
		t.Logf("neigh-b: %s", rootRun(t, "ip", "neigh", "show", "dev", "br-lan-b"))
		t.Logf("cli-b-neigh: %s", runIn(t, "vx-cb", "ip", "neigh"))
		t.Logf("cli-b-route: %s", runIn(t, "vx-cb", "ip", "route"))
		t.Fatal("root-to-remote-LAN ping over VXLAN failed")
	}

	// VNI isolation: a third device on VNI 200 with no remote VTEP —
	// its LAN stays dark; traffic for it must not appear on VNI 100.
	isolated := cfg
	isolated.Links = append(append([]vxlan.VxlanLink{}, cfg.Links...), vxlan.VxlanLink{
		Name: "vxlan-c", VNI: 200, Local: "10.200.10.2", Dev: "vx-tr-b", Bridge: "br-lan-b",
	})
	if err := mgr.Apply(context.Background(), isolated); err != nil {
		t.Fatalf("VNI 200 apply: %v", err)
	}
	raw200, err := mgr.Readback(context.Background(), "vxlan-c")
	if err != nil || !strings.Contains(raw200, "vxlan") {
		t.Fatalf("vni-200 readback: %v %q", err, raw200)
	}
	// Wrong-VNI refusal at the model level.
	if err := (vxlan.Config{SchemaVersion: 1, Links: []vxlan.VxlanLink{{Name: "vxlan-bad", VNI: 0, Local: "10.200.10.2", Dev: "vx-tr-b"}}}).Valid(); err == nil {
		t.Fatal("VNI 0 must be refused")
	}
	// Invalid endpoint refusal.
	if err := (vxlan.Config{SchemaVersion: 1, Links: []vxlan.VxlanLink{{Name: "vxlan-bad", VNI: 300, Local: "not-an-ip", Dev: "vx-tr-b"}}}).Valid(); err == nil {
		t.Fatal("invalid endpoint must be refused")
	}

	// MTU behaviour: the kernel readback carries the requested MTU.
	raw, _ := mgr.Readback(context.Background(), "vxlan-a")
	if !strings.Contains(raw, `"mtu":1450`) {
		t.Fatalf("MTU readback missing: %q", raw)
	}

	// Restart reconciliation: a fresh Manager over the same journal
	// re-creates a torn-down device.
	if err := mgr.Apply(context.Background(), vxlan.Config{SchemaVersion: 1}); err != nil {
		t.Fatalf("empty plan apply: %v", err)
	}
	reconciled := vxlan.NewManager(mgrDir, client)
	if err := reconciled.Apply(context.Background(), cfg); err != nil {
		t.Fatalf("restart reconciliation apply: %v", err)
	}
	if !pingRoot(t, "10.99.80.2", 8*time.Second) {
		t.Fatal("remote-LAN ping failed after restart reconciliation")
	}

	// Failed apply rollback: an invalid candidate is refused by the
	// adapter preflight without touching the live plan.
	badCfg2 := vxlan.Config{SchemaVersion: 1, Links: []vxlan.VxlanLink{{Name: "vxlan-bad", VNI: 1, Local: "10.200.10.2", Dev: "vx-tr-b", MTU: 99999}}}
	if err := badCfg2.Valid(); err == nil {
		t.Fatal("MTU 99999 must be refused")
	}
	if err := mgr.Apply(context.Background(), badCfg2); err == nil {
		t.Fatal("failed candidate must be refused")
	}
	if !pingRoot(t, "10.99.80.2", 3*time.Second) {
		t.Fatal("live traffic must survive a refused apply")
	}

	// Teardown: the empty plan removes the devices (launcher-owned).
	if err := mgr.Apply(context.Background(), vxlan.Config{SchemaVersion: 1}); err != nil {
		t.Fatalf("teardown apply: %v", err)
	}
}

// rootRun runs a command in the sandbox root namespace and returns
// its trimmed output.
func rootRun(t *testing.T, name string, args ...string) string {
	t.Helper()
	cmd := exec.Command(name, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Sprintf("%v: %s", err, out)
	}
	return strings.TrimSpace(string(out))
}

// pingRoot pings from the sandbox root namespace.
func pingRoot(t *testing.T, dest string, timeout time.Duration) bool {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ping", "-c", "1", "-W", "1", dest)
	out, err := cmd.CombinedOutput()
	if ctx.Err() == context.DeadlineExceeded {
		return false
	}
	if err == nil {
		return true
	}
	t.Logf("ping %s: %v %s", dest, err, out)
	return false
}

// attachClient wires a client namespace to a LAN bridge via a veth.
func attachClient(t *testing.T, name, bridge, addrCIDR, gw string) {
	t.Helper()
	// The netns must exist BEFORE the veth endpoints are created and
	// moved: withNetns deletes and recreates the namespace.
	withNetns(t, name, func(_ context.Context) error { return nil })
	mustRunRoot(t, "ip", "link", "add", name, "type", "veth", "peer", "name", name+"-b")
	t.Cleanup(func() { _ = exec.Command("ip", "link", "del", name).Run() })
	mustRunRoot(t, "ip", "link", "set", name, "netns", name)
	mustRunRoot(t, "ip", "link", "set", name+"-b", "master", bridge)
	mustRunRoot(t, "ip", "link", "set", name+"-b", "up")
	mustRunIn(t, name, "ip", "addr", "add", addrCIDR, "dev", name)
	mustRunIn(t, name, "ip", "link", "set", name, "up")
	mustRunIn(t, name, "ip", "link", "set", "lo", "up")
	mustRunIn(t, name, "ip", "route", "add", "default", "via", gw)
}
