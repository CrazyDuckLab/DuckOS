//go:build linux

// routelaunch/routelaunch_test.go: the scoped launcher contracts —
// the closed operation allowlist, the owned table and rule-priority
// bands, and a full socket round trip against an in-process server.
package routelaunch

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestValidateRequestAllowlist(t *testing.T) {
	cases := []struct {
		name    string
		req     Request
		wantErr string
	}{
		{"ping", Request{Op: OpPing}, ""},
		{"route show owned", Request{Op: OpRouteShow, Table: 10100}, ""},
		{"route show main table refused", Request{Op: OpRouteShow, Table: 254}, "owned private range"},
		{"route show zero refused", Request{Op: OpRouteShow, Table: 0}, "owned private range"},
		{"route replace owned", Request{Op: OpRouteRepl, Table: 10100, Args: []string{"default", "via", "192.0.2.1", "dev", "wan0"}}, ""},
		{"route replace hostile arg", Request{Op: OpRouteRepl, Table: 10100, Args: []string{"default; reboot"}}, "not canonical"},
		{"route replace empty tail", Request{Op: OpRouteRepl, Table: 10100}, "bounded argument tail"},
		{"rule add in band", Request{Op: OpRuleAdd, Table: 10100, Priority: 20100, From: "10.0.0.0/8"}, ""},
		{"rule add outside band", Request{Op: OpRuleAdd, Table: 10100, Priority: 100, From: "10.0.0.0/8"}, "managed band"},
		{"rule add without selector", Request{Op: OpRuleAdd, Table: 10100, Priority: 20100}, "needs a selector"},
		{"rule del by priority alone", Request{Op: OpRuleDel, Table: 10100, Priority: 20100}, ""},
		{"addr show", Request{Op: OpAddrShow, Args: []string{"wan0"}}, ""},
		{"addr show hostile", Request{Op: OpAddrShow, Args: []string{"wan0;x"}}, "canonical interface"},
		{"tproxy up", Request{Op: OpTPRoxyUp}, ""},
		{"tproxy down", Request{Op: OpTPRoxyDown}, ""},
		{"unknown op", Request{Op: "reboot"}, "unknown operation"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ValidateRequest(tc.req)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("expected success, got %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("expected error containing %q, got %v", tc.wantErr, err)
			}
		})
	}
}

func TestServerRoundTripThroughSocket(t *testing.T) {
	dir := t.TempDir()
	socket := filepath.Join(dir, "route-launcher.sock")
	var executed [][]string
	srv := &Server{
		AllowTestDir: true,
		Run: func(_ context.Context, args []string) ([]byte, error) {
			if len(args) == 0 {
				return []byte{}, nil // ping
			}
			executed = append(executed, args)
			if args[0] == "route" && len(args) >= 2 && args[1] == "show" {
				return []byte("default via 192.0.2.1 dev wan0 metric 100\n"), nil
			}
			return []byte{}, nil
		},
		AgentUID: 0, // in-process harness runs with the current uid
	}
	if err := srv.Listen(socket); err != nil {
		t.Fatalf("listen: %v", err)
	}
	go func() { _ = srv.Serve() }()
	t.Cleanup(func() { _ = srv.Close() })

	client := &Client{Socket: socket}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if client.Available() {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !client.Available() {
		t.Fatal("launcher never became reachable")
	}
	if err := client.RouteReplace(context.Background(), 10100, "default", "via", "192.0.2.1", "metric", "100", "dev", "wan0"); err != nil {
		t.Fatalf("route replace: %v", err)
	}
	if err := client.RouteDel(context.Background(), 10100, "default", "dev", "wan1"); err != nil {
		t.Fatalf("route del: %v", err)
	}
	if err := client.RuleAdd(context.Background(), 10100, 20100, "10.0.0.0/8"); err != nil {
		t.Fatalf("rule add: %v", err)
	}
	if err := client.RuleDel(context.Background(), 10100, 20100, ""); err != nil {
		t.Fatalf("rule del by priority: %v", err)
	}
	// Main-table writes are refused end to end, not just at the
	// protocol layer.
	if err := client.RouteReplace(context.Background(), 254, "default", "dev", "wan0"); err == nil {
		t.Fatal("a main-table write must be refused")
	}
	// The fixed tproxy ops produce the exact owned commands.
	if err := client.TProxyUp(context.Background()); err != nil {
		t.Fatalf("tproxy up: %v", err)
	}
	tproxySeen := false
	for _, cmd := range executed {
		if strings.Join(cmd, " ") == "route replace local 0.0.0.0/0 dev lo table 10900" || strings.Join(cmd, " ") == "rule add iif lo lookup main suppress_prefixlength 0 priority 17998" || strings.Join(cmd, " ") == "rule add fwmark 0x2/0x2 lookup 10900 priority 18000" {
			tproxySeen = true
		}
	}
	if !tproxySeen {
		t.Fatalf("tproxy-up must install the fixed local route, executed: %v", executed)
	}
	if err := client.TProxyDown(context.Background()); err != nil {
		t.Fatalf("tproxy down: %v", err)
	}
	// Readback works.
	out, err := client.RouteShow(context.Background(), 10100)
	if err != nil {
		t.Fatalf("route show: %v", err)
	}
	if !strings.Contains(out, "default via 192.0.2.1 dev wan0") {
		t.Fatalf("readback must carry the committed route, got %q", out)
	}
	if len(executed) < 4 {
		t.Fatalf("expected at least four executed commands, got %d", len(executed))
	}
}

func TestClientUnavailableWithoutSocket(t *testing.T) {
	client := &Client{Socket: filepath.Join(t.TempDir(), "absent.sock")}
	if client.Available() {
		t.Fatal("an absent launcher must report unavailable")
	}
	if _, err := client.RouteShow(context.Background(), 10100); err == nil {
		t.Fatal("route show without the launcher must fail")
	} else if !strings.Contains(err.Error(), "absent") {
		t.Fatalf("honest absence expected, got %v", err)
	}
}
