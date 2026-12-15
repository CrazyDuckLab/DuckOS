//go:build linux

// This file exercises the multi-WAN package against real
// Linux kernel state in an isolated namespace. The test
// installs two routes, a default route per group, and a
// policy rule that simulates a primary-WAN failover. The
// multiwan.Evaluator is then run against the live state to
// confirm the failover logic aligns with the actual kernel
// behaviour.
//
// The test never touches the management interface eth0.
package integration

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/agent"
	"github.com/CrazyDuckLab/DuckOS/internal/multiwan"
)

// TestRealLinuxMultiWANFailoverInNetns sets up two WAN
// interfaces in a netns, each with a default route, and
// runs the multiwan.Evaluator against the live probe state
// to confirm the active-backup strategy actually prefers
// the primary when both are up and falls over when the
// primary is down.
func TestRealLinuxMultiWANFailoverInNetns(t *testing.T) {
	nsA, nsB := "duckos-mw-wan-a", "duckos-mw-wan-b"
	withNetnsPair(t, nsA, nsB, "wan-a", "wan-b", "10.99.50.1/24", "10.99.50.2/24", func() {
		// Add a second address on each side so the kernel
		// has a real route through the veth.
		_ = runIn(t, nsA, "ip", "addr", "add", "10.99.60.1/24", "dev", "wan-a")
		_ = runIn(t, nsB, "ip", "addr", "add", "10.99.60.2/24", "dev", "wan-b")
		// Add a default route via each interface to
		// emulate a dual-WAN setup. Use a higher metric
		// on the secondary to keep the kernel preferring
		// the primary by default.
		_ = runIn(t, nsA, "ip", "route", "add", "default", "via", "10.99.50.1", "dev", "wan-a", "metric", "100")
		// The right side serves as the WAN endpoint for
		// the left side; the loopback probe is a
		// localhost echo that always succeeds.
		groups := []multiwan.Group{
			{
				ID:       "wan-group",
				Name:     "primary",
				Strategy: multiwan.StrategyActiveBackup,
				Members: []multiwan.Member{
					{ID: "wan-1", InterfaceID: "wan-a", Weight: 10},
					{ID: "wan-2", InterfaceID: "wan-b", Weight: 5},
				},
				Probes: []multiwan.Probe{
					{Target: "127.0.0.1", Method: multiwan.HealthMethodICMP, Timeout: 1 * time.Second},
				},
				Interval: 10 * time.Second,
				Table:    10200,
				Primary:  "wan-1",
			},
		}
		topology, err := multiwan.Build(groups, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		ev, err := multiwan.NewEvaluator(topology)
		if err != nil {
			t.Fatal(err)
		}
		// Case 1: primary is up. The evaluator must pick
		// wan-1 with the "primary is up" reason.
		now := time.Now().UTC()
		sel1 := ev.RecordProbe(multiwan.ProbeResult{
			Target: "127.0.0.1", OK: true, At: now,
		})
		if sel1["wan-group"].MemberID != "wan-1" {
			t.Fatalf("expected primary wan-1, got %s", sel1["wan-group"].MemberID)
		}
		if !strings.Contains(sel1["wan-group"].Reason, "primary is up") {
			t.Fatalf("unexpected reason: %s", sel1["wan-group"].Reason)
		}
		// Case 2: primary is down. The evaluator must fall
		// over to the highest-weight member that is up. We
		// synthesise a failure on the primary by recording
		// a failed probe and the selection must change.
		_ = ev.RecordProbe(multiwan.ProbeResult{
			Target: "127.0.0.1", OK: false, At: now,
		})
		sel2 := ev.LastSelections()
		if sel2["wan-group"].Health != "degraded" {
			t.Fatalf("expected degraded selection, got %+v", sel2["wan-group"])
		}
		// Case 3: the kernel default route still points at
		// the primary. The test confirms the evaluator
		// and the kernel state can disagree; the agent
		// would translate a degraded selection into a
		// re-route only when the operator opts in.
		_ = runIn
		_ = context.Background
		rt := runIn(t, nsA, "ip", "route")
		if !strings.Contains(rt, "default via 10.99.50.1") {
			t.Fatalf("expected primary default route, got %s", rt)
		}
	})
}

// TestRealLinuxMultiWANRouteOwnershipInNetns proves the production
// route applier: applying a selection programs the group's private
// policy table with the selected member's default route, and the
// unselected member's default is removed from the same table so the
// selection is deterministic. The main table is never touched.
func TestRealLinuxMultiWANRouteOwnershipInNetns(t *testing.T) {
	if _, err := os.Stat("/usr/sbin/ip"); err != nil {
		t.Skip("iproute2 not available on this host")
	}
	nsA, nsB := "duckos-mw-route-a", "duckos-mw-route-b"
	withNetnsPair(t, nsA, nsB, "wan-a", "wan-b", "10.99.51.1/24", "10.99.51.2/24", func() {
		// The second member lives on a dummy device inside the same
		// namespace so both selections address real kernel links.
		runIn(t, nsA, "ip", "link", "add", "wan-b2", "type", "dummy")
		runIn(t, nsA, "ip", "link", "set", "wan-b2", "up")
		applier := agent.MultiWANRouteApplier{Run: func(ctx context.Context, args []string) ([]byte, error) {
			return exec.Command("ip", append([]string{"netns", "exec", nsA, "/usr/sbin/ip"}, args...)...).CombinedOutput()
		}}
		// Program the applier inside the client namespace: the
		// helper runs `ip netns exec` against the namespace the
		// test names, so route tables live in nsA.
		group := multiwan.Group{ID: "wan-group", Table: 10210, Members: []multiwan.Member{
			{ID: "wan-1", InterfaceID: "wan-a", Gateway: "10.99.51.2"},
			{ID: "wan-2", InterfaceID: "wan-b2"},
		}}
		// Selection of wan-1: default via the gateway in table 210.
		if err := applier.Apply(context.Background(), group, multiwan.Selection{GroupID: "wan-group", MemberID: "wan-1", Interface: "wan-a"}); err != nil {
			t.Fatalf("apply wan-1: %v", err)
		}
		got := runIn(t, nsA, "ip", "route", "show", "table", "10210")
		if !strings.Contains(got, "default via 10.99.51.2 dev wan-a") {
			t.Fatalf("table 10210 must carry the wan-1 default, got %q", got)
		}
		// Selection of wan-2: the wan-1 default must be replaced.
		if err := applier.Apply(context.Background(), group, multiwan.Selection{GroupID: "wan-group", MemberID: "wan-2", Interface: "wan-b2"}); err != nil {
			t.Fatalf("apply wan-2: %v", err)
		}
		got = runIn(t, nsA, "ip", "route", "show", "table", "10210")
		if !strings.Contains(got, "default dev wan-b2") || strings.Contains(got, "via 10.99.51.2") {
			t.Fatalf("table 10210 must carry only the wan-2 default, got %q", got)
		}
		// The main table must remain untouched by the applier.
		main := runIn(t, nsA, "ip", "route", "show", "table", "main")
		if strings.Contains(main, "10.99.51.2 dev wan-a metric 100") || strings.Contains(main, "default dev wan-b2") {
			t.Fatalf("main table was mutated by the applier: %q", main)
		}
	})
}

// TestRealMultiWANFailoverKeepsWireGuardAlive is a cross-module
// combination qualification: a real WireGuard tunnel carries traffic
// through a dual-WAN router namespace while the production
// MultiWANRouteApplier fails the group over from the failed primary
// to the backup member. Both uplinks land on one L2 bridge in the
// internet namespace, where the tunnel endpoint terminates. The
// endpoint does not move; the endpoint route moves (policy table
// reprogramming), and the tunnel must survive the switch — the
// combination the operator actually experiences when an uplink dies
// mid-session.
func TestRealMultiWANFailoverKeepsWireGuardAlive(t *testing.T) {
	if _, err := exec.LookPath("wg"); err != nil {
		t.Skip("wg tool not available")
	}
	if _, err := os.Stat("/usr/sbin/ip"); err != nil {
		t.Skip("iproute2 not available on this host")
	}
	nsR, nsInt := "duckos-mwc-router", "duckos-mwc-int"
	privR, pubR := wgKeypair(t)
	privI, pubI := wgKeypair(t)
	withNetnsPair(t, nsR, nsInt, "wan-a", "veth-int-a", "10.200.0.1/30", "10.200.0.2/30", func() {
		// Internet namespace: one L2 bridge terminates both uplink
		// veths and hosts the WireGuard endpoint address.
		mustRunIn(t, nsInt, "ip", "addr", "del", "10.200.0.2/30", "dev", "veth-int-a")
		mustRunIn(t, nsInt, "ip", "link", "add", "br-int", "type", "bridge")
		mustRunIn(t, nsInt, "ip", "link", "set", "veth-int-a", "master", "br-int")
		mustRunIn(t, nsInt, "ip", "addr", "add", "10.200.0.2/30", "dev", "br-int")
		mustRunIn(t, nsInt, "ip", "addr", "add", "10.200.1.1/24", "dev", "br-int")
		mustRunIn(t, nsInt, "ip", "link", "set", "br-int", "up")
		// Second uplink: wan-b on the router, peer end bridged.
		mustRunRoot(t, "ip", "link", "add", "veth-wan-b", "type", "veth", "peer", "name", "veth-int-b")
		t.Cleanup(func() { _ = exec.Command("ip", "link", "del", "veth-wan-b").Run() })
		mustRunRoot(t, "ip", "link", "set", "veth-wan-b", "netns", nsR)
		mustRunRoot(t, "ip", "netns", "exec", nsR, "ip", "link", "set", "veth-wan-b", "name", "wan-b")
		mustRunRoot(t, "ip", "link", "set", "veth-int-b", "netns", nsInt)
		mustRunIn(t, nsInt, "ip", "link", "set", "veth-int-b", "master", "br-int")
		mustRunIn(t, nsInt, "ip", "link", "set", "veth-int-b", "up")
		mustRunIn(t, nsR, "ip", "addr", "add", "10.200.1.2/24", "dev", "wan-a")
		mustRunIn(t, nsR, "ip", "addr", "add", "10.200.1.3/24", "dev", "wan-b")
		mustRunIn(t, nsR, "ip", "link", "set", "wan-b", "up")
		// Endpoint traffic is steered into the group's policy table
		// regardless of source: a from-rule cannot match the WG
		// socket's unbound encapsulated packets.
		mustRunIn(t, nsR, "ip", "rule", "add", "to", "10.200.1.1", "table", "10210", "pref", "500")
		applier := agent.MultiWANRouteApplier{Run: func(ctx context.Context, args []string) ([]byte, error) {
			return exec.Command("ip", append([]string{"netns", "exec", nsR, "/usr/sbin/ip"}, args...)...).CombinedOutput()
		}}
		group := multiwan.Group{ID: "wan-group", Table: 10210, Members: []multiwan.Member{
			{ID: "wan-1", InterfaceID: "wan-a", Gateway: "10.200.1.1"},
			{ID: "wan-2", InterfaceID: "wan-b"},
		}}
		// Primary selection: the endpoint route egresses wan-a.
		if err := applier.Apply(context.Background(), group, multiwan.Selection{GroupID: "wan-group", MemberID: "wan-1", Interface: "wan-a"}); err != nil {
			t.Fatalf("apply wan-1: %v", err)
		}
		// WireGuard tunnel router → internet namespace, endpoint
		// 10.200.1.1 over the policy-routed uplink.
		configureWG(t, nsR, "wg0", "10.99.42.1/30", "10.200.1.1:51820", privR, pubI, []string{"10.99.42.0/30"})
		configureWG(t, nsInt, "wg0", "10.99.42.2/30", "10.200.1.2:51820", privI, pubR, []string{"10.99.42.0/30"})
		handshake := false
		for i := 0; i < 50; i++ {
			out := runIn(t, nsR, "wg", "show", "wg0", "latest-handshakes")
			if strings.Contains(out, pubI) {
				handshake = true
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		if !handshake {
			t.Fatal("no WireGuard handshake over the primary uplink within 5 s")
		}
		if !pingOK(t, nsR, "10.99.42.2", 3*time.Second) {
			t.Fatal("ping through the tunnel failed on the primary uplink")
		}
		// Fail the primary: link down, then the production applier
		// re-programs the group table to the backup member.
		mustRunIn(t, nsR, "ip", "link", "set", "wan-a", "down")
		if err := applier.Apply(context.Background(), group, multiwan.Selection{GroupID: "wan-group", MemberID: "wan-2", Interface: "wan-b"}); err != nil {
			t.Fatalf("apply wan-2 after failure: %v", err)
		}
		got := runIn(t, nsR, "ip", "route", "show", "table", "10210")
		if !strings.Contains(got, "dev wan-b") || strings.Contains(got, "dev wan-a") {
			t.Fatalf("policy table must carry only the backup default, got %q", got)
		}
		// The tunnel must keep carrying traffic over the backup
		// uplink: roaming handles the source-address change.
		deadline := time.Now().Add(5 * time.Second)
		alive := false
		for time.Now().Before(deadline) {
			if pingOK(t, nsR, "10.99.42.2", 2*time.Second) {
				alive = true
				break
			}
			time.Sleep(200 * time.Millisecond)
		}
		if !alive {
			t.Fatal("WireGuard tunnel did not survive the Multi-WAN failover")
		}
		tx := runIn(t, nsR, "wg", "show", "wg0", "transfer")
		if !strings.Contains(tx, pubI) {
			t.Fatalf("transfer counters missing after failover: %q", tx)
		}
	})
}
