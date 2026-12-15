//go:build linux

package agent

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/CrazyDuckLab/DuckOS/internal/xray"
)

type fakeProxyRuntime struct {
	mu           sync.Mutex
	transform    func(context.Context, xray.Config) (xray.Config, error)
	last         xray.Config
	active, fail bool
	stops        int
}

func (f *fakeProxyRuntime) SetConfigTransform(fn func(context.Context, xray.Config) (xray.Config, error)) {
	f.transform = fn
}
func (f *fakeProxyRuntime) ValidateConfig(context.Context, xray.Config) error { return nil }
func (f *fakeProxyRuntime) State() xray.State {
	f.mu.Lock()
	defer f.mu.Unlock()
	return xray.State{Active: f.active}
}
func (f *fakeProxyRuntime) Stop() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.active = false
	f.stops++
	return nil
}
func (f *fakeProxyRuntime) ApplyWith(ctx context.Context, _ []xray.Server, _ []xray.User) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail {
		return errors.New("runtime unavailable")
	}
	cfg, err := f.transform(ctx, xray.Config{Inbounds: []xray.Inbound{{Tag: "legacy", Port: 443}}, Outbounds: []xray.Outbound{{Tag: "direct", Protocol: "freedom"}}})
	if err != nil {
		return err
	}
	f.last = cfg
	f.active = true
	return nil
}

type rejectProxyCatalog struct {
	xray.CatalogPersistence
	reject bool
}

func (c *rejectProxyCatalog) ListServers(ctx context.Context) ([]xray.Server, error) {
	if c.reject {
		return nil, errors.New("catalog uncertain")
	}
	return c.CatalogPersistence.ListServers(ctx)
}
func proxyIntentFixture() *xray.RouterIntent {
	return &xray.RouterIntent{Version: 1, IPv6Mode: "explicit-only", Outbounds: []xray.RouterOutbound{{ID: "edge", Protocol: "socks", Address: "10.0.2.2", Port: 1080}}, Clients: []xray.RouterClient{{ID: "device", InterfaceID: "lan", Sources: []string{"10.0.1.2/32"}, DefaultOutbound: "edge", DNSResolver: "192.0.2.53", DNSOutbound: "edge", OnFailure: "fail-closed"}}}
}
func TestRouterControlComposesEveryCatalogReloadAndStopsOnUnknownState(t *testing.T) {
	cat, err := xray.OpenFileCatalog(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	source := &rejectProxyCatalog{CatalogPersistence: cat}
	runtime := &fakeProxyRuntime{}
	control := &RouterProxyControl{runtime: runtime, catalog: source}
	runtime.SetConfigTransform(control.compose)
	intent := proxyIntentFixture()
	if err := control.Preflight(t.Context(), nil, intent); err != nil {
		t.Fatal(err)
	}
	if err := control.Apply(t.Context(), intent); err != nil {
		t.Fatal(err)
	}
	intent.Clients[0].DefaultOutbound = "direct"
	if err := runtime.ApplyWith(t.Context(), nil, nil); err != nil {
		t.Fatal(err)
	}
	if len(runtime.last.Inbounds) != 3 || runtime.last.Routing.Rules[len(runtime.last.Routing.Rules)-1].OutboundTag != "router-out-edge" {
		t.Fatal("catalog reload lost proxy state or caller aliased network intent")
	}
	source.reject = true
	if err := control.Apply(t.Context(), proxyIntentFixture()); err == nil || runtime.active || runtime.stops != 1 {
		t.Fatal("unavailable authoritative catalog did not stop runtime")
	}
	source.reject = false
	if err := control.Restore(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	if len(runtime.last.Inbounds) != 1 {
		t.Fatal("rollback did not remove proxy listeners while preserving legacy server")
	}
	unsupported := proxyIntentFixture()
	unsupported.Clients[0].OnFailure = "fallback-direct"
	if err := control.Preflight(t.Context(), nil, unsupported); err == nil {
		t.Fatal("production advertised fallback without trusted health supervision")
	}
}
func TestRouterSecretsRejectWrongPurposeAndRevokedRevisions(t *testing.T) {
	life := makeLifecycle(t)
	resolve := life.RouterSecretResolver()
	const id = "abcdefabcdefabcdefabcdefabcdefab"
	ref, err := life.store.Put(id, "xray-credential", []byte("11111111-2222-3333-4444-555555555555"))
	if err != nil {
		t.Fatal(err)
	}
	key := xray.KeyRef{VaultID: ref.ID, Revision: ref.Revision, KeyID: ref.KeyID}
	if _, err := resolve(t.Context(), key, "xray-credential"); err != nil {
		t.Fatal(err)
	}
	if _, err := resolve(t.Context(), key, "tls-private"); err == nil {
		t.Fatal("outbound consumed a private TLS key purpose")
	}
	next, err := life.store.Put(id, "xray-credential", []byte("22222222-3333-4444-5555-666666666666"))
	if err != nil {
		t.Fatal(err)
	}
	// Put creates an immutable revision; it deliberately does not revoke a
	// previous reference. Network rollback may use that reference until the
	// Owner explicitly tombstones it. Never silently select the newest key.
	if _, err := resolve(t.Context(), key, "xray-credential"); err != nil {
		t.Fatal("valid pinned immutable revision was implicitly revoked")
	}
	if err := life.Revoke(ref.ID, ref.Revision, "owner", "complete rotation"); err != nil {
		t.Fatal(err)
	}
	if _, err := resolve(t.Context(), key, "xray-credential"); err == nil {
		t.Fatal("explicitly revoked old revision remained usable")
	}
	key = xray.KeyRef{VaultID: next.ID, Revision: next.Revision, KeyID: next.KeyID}
	if err := life.Revoke(next.ID, next.Revision, "owner", "test revoke"); err != nil {
		t.Fatal(err)
	}
	if _, err := resolve(t.Context(), key, "xray-credential"); err == nil {
		t.Fatal("revoked credential remained usable")
	}
}
