//go:build linux

// agent/transport_health_test.go: hysteresis and fallback-direct
// authorisation contracts.
package agent

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/CrazyDuckLab/DuckOS/internal/xray"
)

func healthIntent() *xray.RouterIntent {
	return &xray.RouterIntent{
		Version: 1, IPv6Mode: "explicit-only",
		Outbounds: []xray.RouterOutbound{{ID: "up", Protocol: "socks", Address: "10.100.0.9", Port: 1080}},
		Clients: []xray.RouterClient{{
			ID: "c1", InterfaceID: "lan0", Sources: []string{"10.50.0.64/26"},
			DefaultOutbound: "up", DNSResolver: "9.9.9.9", DNSOutbound: "up",
			OnFailure: "fallback-direct",
		}},
	}
}

func TestTransportHealthHysteresis(t *testing.T) {
	calls := 0
	h := NewTransportHealth()
	h.dialer = func(context.Context, string) error {
		calls++
		if calls <= 3 {
			return errors.New("refused")
		}
		return nil
	}
	intent := healthIntent()
	if down := h.Down(); down != nil {
		t.Fatalf("unknown health must never report down, got %v", down)
	}
	for i := 0; i < 3; i++ {
		h.Observe(context.Background(), intent)
	}
	if down := h.Down(); down == nil || !down["10.100.0.9:1080"] {
		t.Fatalf("three consecutive failures must latch down, got %v", down)
	}
	// One success is not recovery (hysteresis).
	h.Observe(context.Background(), intent)
	if down := h.Down(); down == nil || !down["10.100.0.9:1080"] {
		t.Fatal("one success must not release a latched down transport")
	}
	// Two consecutive successes release it.
	h.Observe(context.Background(), intent)
	if down := h.Down(); down != nil {
		t.Fatalf("two consecutive successes must recover, got %v", down)
	}
}

func TestTransportHealthFailuresDoNotOutweighSuccessStreak(t *testing.T) {
	h := NewTransportHealth()
	results := []error{errors.New("x"), nil, errors.New("y"), nil}
	calls := 0
	h.dialer = func(context.Context, string) error {
		err := results[calls%len(results)]
		calls++
		return err
	}
	intent := healthIntent()
	for i := 0; i < 8; i++ {
		h.Observe(context.Background(), intent)
	}
	// Alternating results never reach three consecutive failures, so
	// the transport must stay up: only proven-down upstreams appear.
	if down := h.Down(); down != nil {
		t.Fatalf("alternating results must not latch down, got %v", down)
	}
}

func TestFallbackDirectRequiresHealthSupervision(t *testing.T) {
	// Without the prober the user-authorized fallback-direct is
	// refused exactly as before.
	control := &RouterProxyControl{runtime: &fakeProxyRuntime{}, catalog: &passProxyCatalog{}}
	err := control.Preflight(context.Background(), nil, healthIntent())
	if err == nil || !strings.Contains(err.Error(), "health supervision") {
		t.Fatalf("fallback-direct without supervision must be refused, got %v", err)
	}
	// With the prober wired it is admitted.
	control.AttachTransportHealth(NewTransportHealth())
	if err := control.Preflight(context.Background(), nil, healthIntent()); err != nil {
		t.Fatalf("fallback-direct with supervision must be admitted, got %v", err)
	}
}

// passProxyCatalog admits every catalog read for the preflight path.
type passProxyCatalog struct {
	xray.CatalogPersistence
}

func (c *passProxyCatalog) ListServers(ctx context.Context) ([]xray.Server, error) {
	return nil, nil
}
