// pinned_dial_test.go: the CA-015 contract — the guarded dialer
// resolves ONCE, validates the whole answer, and dials a validated
// address literal; the classic rebinding window between the check and
// the connection cannot reopen. Runs entirely against a controlled
// resolver; no host networking is touched (unroutable documentation
// ranges stand in for public space).
package ximport

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"
	"time"
)

func TestGuardedDialerResolvesOnceAndDialsValidatedIP(t *testing.T) {
	lookups := 0
	restore := resolveHost
	resolveHost = func(_ context.Context, host string) ([]net.IPAddr, error) {
		lookups++
		// Documentation ranges (TEST-NET-3): public-shaped but
		// unroutable, so the dial fails after the address is pinned.
		return []net.IPAddr{
			{IP: net.ParseIP("203.0.113.10")},
			{IP: net.ParseIP("203.0.113.11")},
		}, nil
	}
	defer func() { resolveHost = restore }()

	var dialed []string
	restoreDial := dialNetwork
	dialNetwork = func(_ context.Context, _, address string) (net.Conn, error) {
		dialed = append(dialed, address)
		return nil, errors.New("capture: no connection")
	}
	defer func() { dialNetwork = restoreDial }()

	g := &guardedDialer{}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, err := g.DialContext(ctx, "tcp", "rebind.example:443")
	if err == nil {
		t.Fatal("the capture dial must fail")
	}
	if lookups != 1 {
		t.Fatalf("the resolver must be consulted exactly once, got %d lookups", lookups)
	}
	// The dial went to the validated address literals, never to the
	// hostname: a re-resolution at dial time cannot happen.
	if len(dialed) != 2 || dialed[0] != "203.0.113.10:443" || dialed[1] != "203.0.113.11:443" {
		t.Fatalf("the dial must target the validated addresses in order, got %v", dialed)
	}
}

func TestGuardedDialerRefusesMixedPrivateAnswer(t *testing.T) {
	restore := resolveHost
	resolveHost = func(_ context.Context, _ string) ([]net.IPAddr, error) {
		// A hostile answer mixing a public and a private address is
		// refused wholesale, before any dial.
		return []net.IPAddr{
			{IP: net.ParseIP("203.0.113.10")},
			{IP: net.ParseIP("192.168.1.5")},
		}, nil
	}
	defer func() { resolveHost = restore }()

	g := &guardedDialer{}
	_, err := g.DialContext(context.Background(), "tcp", "mixed.example:443")
	if err == nil || !strings.Contains(err.Error(), "restricted address") {
		t.Fatalf("a mixed answer must be refused before any dial, got %v", err)
	}
}

func TestGuardedDialerRefusesLoopbackAndIPv6ULATargets(t *testing.T) {
	cases := map[string]string{
		"loopback": "127.0.0.1",
		"ula":      "fd00::1",
	}
	for name, ip := range cases {
		restore := resolveHost
		resolveHost = func(_ context.Context, _ string) ([]net.IPAddr, error) {
			return []net.IPAddr{{IP: net.ParseIP(ip)}}, nil
		}
		g := &guardedDialer{}
		_, err := g.DialContext(context.Background(), "tcp", name+".example:443")
		resolveHost = restore
		if err == nil || !strings.Contains(err.Error(), "restricted address") {
			t.Fatalf("%s target must be refused, got %v", name, err)
		}
	}
}
