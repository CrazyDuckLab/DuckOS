package agent

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/multiwan"
	"github.com/CrazyDuckLab/DuckOS/internal/routelaunch"
)

// launcherFixture starts an in-process scoped launcher over a real
// unix socket backed by a scripted ip(8).
func launcherFixture(t *testing.T, script func(args []string) ([]byte, error)) (*routelaunch.Client, *[][]string) {
	t.Helper()
	dir := t.TempDir()
	socket := filepath.Join(dir, "route-launcher.sock")
	var executed [][]string
	srv := &routelaunch.Server{AllowTestDir: true, Run: func(_ context.Context, args []string) ([]byte, error) {
		if len(args) == 0 {
			return []byte{}, nil // ping
		}
		executed = append(executed, args)
		return script(args)
	}}
	if err := srv.Listen(socket); err != nil {
		t.Fatalf("launcher listen: %v", err)
	}
	go func() { _ = srv.Serve() }()
	t.Cleanup(func() { _ = srv.Close() })
	client := &routelaunch.Client{Socket: socket}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && !client.Available() {
		time.Sleep(20 * time.Millisecond)
	}
	if !client.Available() {
		t.Fatal("launcher never became reachable")
	}
	return client, &executed
}

func sampleMwGroup() multiwan.Group {
	return multiwan.Group{
		ID: "wan-group", Name: "primary", Strategy: multiwan.StrategyActiveBackup,
		Members: []multiwan.Member{
			{ID: "wan-1", InterfaceID: "wan0", Gateway: "192.0.2.1", Weight: 10},
			{ID: "wan-2", InterfaceID: "wan1", Gateway: "198.51.100.1", Weight: 5},
		},
		Interval: time.Second, Table: 10100, Primary: "wan-1",
		Selector: "10.0.0.0/8",
	}
}

func TestMultiWANApplierLauncherModeProgramsAndVerifies(t *testing.T) {
	client, executed := launcherFixture(t, func(args []string) ([]byte, error) {
		joined := strings.Join(args, " ")
		if strings.HasPrefix(joined, "route show table") {
			return []byte("default via 192.0.2.1 dev wan0 metric 100\n"), nil
		}
		return []byte{}, nil
	})
	applier := MultiWANRouteApplier{Launcher: client}
	g := sampleMwGroup()
	sel := multiwan.Selection{GroupID: g.ID, MemberID: "wan-1", Interface: "wan0"}
	if err := applier.Apply(context.Background(), g, sel); err != nil {
		t.Fatalf("apply: %v", err)
	}
	joined := func(i int) string { return strings.Join((*executed)[i], " ") }
	if !strings.Contains(joined(0), "route replace table 10100 default via 192.0.2.1 metric 100 dev wan0") {
		t.Fatalf("expected deterministic replace, got %q", joined(0))
	}
	if !strings.Contains(joined(1), "route del table 10100 default dev wan1") {
		t.Fatalf("expected stale default removal, got %q", joined(1))
	}
	// The selector rule is installed at the deterministic priority.
	foundRule := false
	for _, cmd := range *executed {
		if strings.HasPrefix(strings.Join(cmd, " "), "rule add from 10.0.0.0/8 lookup 10100 priority 20100") {
			foundRule = true
		}
	}
	if !foundRule {
		t.Fatalf("selector rule must be installed at priority 20100, executed: %v", *executed)
	}
	// The readback proved the selection, so the final command is the
	// route show.
	if !strings.Contains(joined(len(*executed)-1), "route show table 10100") {
		t.Fatalf("apply must finish with a readback, got %q", joined(len(*executed)-1))
	}
}

func TestMultiWANApplierLauncherModeVerifyFailsClosed(t *testing.T) {
	client, _ := launcherFixture(t, func(args []string) ([]byte, error) {
		if strings.HasPrefix(strings.Join(args, " "), "route show table") {
			return []byte("default dev wan1 metric 100\n"), nil
		}
		return []byte{}, nil
	})
	applier := MultiWANRouteApplier{Launcher: client}
	g := sampleMwGroup()
	sel := multiwan.Selection{GroupID: g.ID, MemberID: "wan-1", Interface: "wan0"}
	err := applier.Apply(context.Background(), g, sel)
	if err == nil || !strings.Contains(err.Error(), "does not prove the selected member") {
		t.Fatalf("a readback that contradicts the selection must fail the apply, got %v", err)
	}
}

func TestMultiWANApplierSelectorClearedRemovesRule(t *testing.T) {
	client, executed := launcherFixture(t, func(args []string) ([]byte, error) {
		if strings.HasPrefix(strings.Join(args, " "), "route show table") {
			return []byte("default via 192.0.2.1 dev wan0 metric 100\n"), nil
		}
		return []byte{}, nil
	})
	applier := MultiWANRouteApplier{Launcher: client}
	g := sampleMwGroup()
	g.Selector = ""
	if err := applier.Apply(context.Background(), g, multiwan.Selection{GroupID: g.ID, MemberID: "wan-1", Interface: "wan0"}); err != nil {
		t.Fatalf("apply: %v", err)
	}
	foundDel := false
	for _, cmd := range *executed {
		if strings.HasPrefix(strings.Join(cmd, " "), "rule del lookup 10100 priority 20100") {
			foundDel = true
		}
	}
	if !foundDel {
		t.Fatalf("a cleared selector must remove the stale rule, executed: %v", *executed)
	}
}

func TestMultiWANApplierUnownedTableRefused(t *testing.T) {
	applier := MultiWANRouteApplier{}
	g := sampleMwGroup()
	g.Table = 0
	err := applier.Apply(context.Background(), g, multiwan.Selection{GroupID: g.ID, MemberID: "wan-1", Interface: "wan0"})
	if !errors.Is(err, ErrTableUnowned) {
		t.Fatalf("table 0 must be refused, got %v", err)
	}
}
