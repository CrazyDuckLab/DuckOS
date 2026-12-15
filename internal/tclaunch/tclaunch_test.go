//go:build linux

// tclaunch/tclaunch_test.go: the scoped tc launcher contracts — the
// closed allowlist over owned handles, and a full socket round trip.
package tclaunch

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
		{"observe owned link", Request{Op: OpObserve, Link: "wan0"}, ""},
		{"observe hostile link", Request{Op: OpObserve, Link: "wan0;reboot"}, "not canonical"},
		{"cafe qdisc on owned handle", Request{Op: OpMutate, Args: []string{"qdisc", "replace", "dev", "wan0", "root", "handle", "100:", "cake", "bandwidth", "90mbit"}}, ""},
		{"hostile argument", Request{Op: OpMutate, Args: []string{"qdisc", "replace; reboot", "dev", "wan0", "root"}}, "not canonical"},
		{"foreign handle refused", Request{Op: OpMutate, Args: []string{"qdisc", "replace", "dev", "wan0", "root", "handle", "8001:", "cake"}}, "outside the owned numbering"},
		{"foreign dev refused", Request{Op: OpMutate, Args: []string{"qdisc", "replace", "dev", "wan0 dhcp", "root"}}, "not canonical"},
		{"unknown kind", Request{Op: OpMutate, Args: []string{"neigh", "show"}}, "not canonical"},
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
	socket := filepath.Join(dir, "tc-launcher.sock")
	var executed [][]string
	srv := NewServer(ServerConfig{AllowTestDir: true, Run: func(_ context.Context, args []string) ([]byte, error) {
		if len(args) == 0 {
			return nil, nil // ping
		}
		executed = append(executed, args)
		return []byte(`[{"kind":"qdisc","handle":"100:","name":"cake"}]`), nil
	}})
	if err := srv.Listen(socket); err != nil {
		t.Fatalf("listen: %v", err)
	}
	go func() { _ = srv.Serve() }()
	t.Cleanup(func() { _ = srv.Close() })

	client := &Client{Socket: socket}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && !client.Available() {
		time.Sleep(20 * time.Millisecond)
	}
	if !client.Available() {
		t.Fatal("launcher never became reachable")
	}
	if err := client.Mutate(context.Background(), "qdisc", "replace", "dev", "wan0", "root", "handle", "100:", "cake", "bandwidth", "90mbit"); err != nil {
		t.Fatalf("mutate: %v", err)
	}
	if err := client.LinkCheck(context.Background(), "wan0"); err != nil {
		t.Fatalf("link check: %v", err)
	}
	// A foreign handle is refused end to end.
	if err := client.Mutate(context.Background(), "qdisc", "replace", "dev", "wan0", "root", "handle", "8001:", "cake"); err == nil {
		t.Fatal("a foreign handle must be refused")
	}
	out, err := client.Observe(context.Background(), "wan0")
	if err != nil {
		t.Fatalf("observe: %v", err)
	}
	if !strings.Contains(out, "cake") {
		t.Fatalf("observation must carry qdisc state, got %q", out)
	}
	if len(executed) < 4 {
		t.Fatalf("expected at least four executed commands, got %d", len(executed))
	}
}

func TestClientAbsentSocketHonest(t *testing.T) {
	client := &Client{Socket: filepath.Join(t.TempDir(), "absent.sock")}
	if client.Available() {
		t.Fatal("an absent launcher must report unavailable")
	}
	if err := client.Mutate(context.Background(), "qdisc", "show"); err == nil {
		t.Fatal("mutate without the launcher must fail")
	}
}
