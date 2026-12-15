package agent

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"

	"github.com/CrazyDuckLab/DuckOS/internal/network"
	"github.com/CrazyDuckLab/DuckOS/internal/xray"
)

// RouterProxyControl owns no durable catalog or network journal. The network
// Safe Apply supplies before/candidate and owns crash recovery; this controller
// composes that intent with the authoritative Xray catalog on every reload.
// It performs no kernel mutations and never grants capabilities to Xray/Agent.
type RouterProxyControl struct {
	mu      sync.Mutex
	runtime proxyRuntime
	catalog xray.CatalogPersistence
	secrets xray.RouterSecrets
	intent  atomic.Pointer[xray.RouterIntent]
	// health is the trusted upstream observer; when wired it
	// supplies transportDown to the renderer and authorises the
	// user-configured fallback-direct decision. Nil keeps the
	// historical fail-closed refusal.
	health *TransportHealth
	// policies supplies the persisted policy-studio rules; wired by
	// the composition root when the center store is available.
	policies func(context.Context) ([]xray.Policy, error)
}

// AttachTransportHealth wires upstream health supervision. After
// this call a user-configured fallback-direct is accepted in
// preflight and honoured when a transport is proven down.
func (c *RouterProxyControl) AttachTransportHealth(h *TransportHealth) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.health = h
}

// AttachPolicies wires the persisted policy-studio rules into every
// composed runtime configuration.
func (c *RouterProxyControl) AttachPolicies(source func(context.Context) ([]xray.Policy, error)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.policies = source
}

type proxyRuntime interface {
	ApplyWith(context.Context, []xray.Server, []xray.User) error
	SetConfigTransform(func(context.Context, xray.Config) (xray.Config, error))
	ValidateConfig(context.Context, xray.Config) error
	State() xray.State
	Stop() error
}

func NewRouterProxyControl(rt *xray.Runtime, cat xray.CatalogPersistence, secrets xray.RouterSecrets) (*RouterProxyControl, error) {
	if rt == nil || cat == nil {
		return nil, errors.New("Xray router runtime/catalog unavailable")
	}
	c := &RouterProxyControl{runtime: rt, catalog: cat, secrets: secrets}
	rt.SetConfigTransform(c.compose)
	return c, nil
}
func (c *RouterProxyControl) compose(ctx context.Context, base xray.Config) (xray.Config, error) {
	// Never use stale catalog-derived settings after an uncertain revocation.
	if _, err := c.catalog.ListServers(ctx); err != nil {
		return xray.Config{}, errors.New("Xray catalog unavailable; router remains fail-closed")
	}
	cfg, err := xray.RenderRouterInto(ctx, base, c.intent.Load(), c.secrets, c.health.Down())
	if err != nil {
		return xray.Config{}, err
	}
	if c.policies != nil {
		policies, perr := c.policies(ctx)
		if perr != nil {
			return xray.Config{}, errors.New("Xray policy store unavailable; router remains fail-closed")
		}
		if err := xray.RenderPoliciesInto(&cfg, policies); err != nil {
			return xray.Config{}, err
		}
	}
	return cfg, nil
}

// Intent returns the live router intent (health prober seam).
func (c *RouterProxyControl) Intent() *xray.RouterIntent {
	return c.intent.Load()
}

func cloneRouterIntent(intent *xray.RouterIntent) (*xray.RouterIntent, error) {
	if err := intent.Validate(); err != nil {
		return nil, err
	}
	if intent == nil {
		return nil, nil
	}
	raw, err := json.Marshal(intent)
	if err != nil {
		return nil, err
	}
	var copy xray.RouterIntent
	if err := json.Unmarshal(raw, &copy); err != nil {
		return nil, err
	}
	return &copy, nil
}
func (c *RouterProxyControl) Preflight(ctx context.Context, before, next *xray.RouterIntent) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := before.Validate(); err != nil {
		return err
	}
	if err := next.Validate(); err != nil {
		return err
	}
	if next != nil {
		for _, client := range next.Clients {
			if client.OnFailure == "fallback-direct" && c.health == nil {
				return errors.New("automatic direct fallback is unavailable until trusted upstream health supervision is attached")
			}
		}
	}
	cfg, err := xray.RenderRouterInto(ctx, xray.Config{}, next, c.secrets, nil)
	if err != nil {
		return err
	}
	if next == nil {
		return nil
	}
	return c.runtime.ValidateConfig(ctx, cfg)
}
func (c *RouterProxyControl) reconcile(ctx context.Context) error {
	servers, err := c.catalog.ListServers(ctx)
	if err != nil {
		_ = c.runtime.Stop()
		return errors.New("Xray catalog unavailable; runtime stopped")
	}
	var users []xray.User
	for _, server := range servers {
		rows, err := c.catalog.ListUsers(ctx, server.ID)
		if err != nil {
			_ = c.runtime.Stop()
			return errors.New("Xray user catalog unavailable; runtime stopped")
		}
		users = append(users, rows...)
	}
	return c.runtime.ApplyWith(ctx, servers, users)
}
func (c *RouterProxyControl) Apply(ctx context.Context, next *xray.RouterIntent) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	copy, err := cloneRouterIntent(next)
	if err != nil {
		return err
	}
	c.intent.Store(copy)
	// Failure is handled by the outer durable Safe Apply rollback. Do not claim
	// that old kernel/runtime state was restored merely by changing this pointer.
	return c.reconcile(ctx)
}
func (c *RouterProxyControl) Restore(ctx context.Context, before *xray.RouterIntent) error {
	return c.Apply(ctx, before)
}
func routerIntentHash(intent *xray.RouterIntent) [32]byte {
	raw, _ := json.Marshal(intent)
	return sha256.Sum256(raw)
}
func (c *RouterProxyControl) Verify(ctx context.Context, want *xray.RouterIntent) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if routerIntentHash(c.intent.Load()) != routerIntentHash(want) {
		return errors.New("router runtime intent differs from network transaction")
	}
	runtimeState := c.runtime.State()
	if runtimeState.RecoveryRequired {
		return errors.New("router runtime requires recovery")
	}
	if want != nil && !runtimeState.Active {
		return errors.New("router runtime is not active")
	}
	if _, err := c.catalog.ListServers(ctx); err != nil {
		return errors.New("authoritative router catalog unavailable")
	}
	return nil
}

func (c *RouterProxyControl) RouterStatus() network.RouterServiceStatus {
	c.mu.Lock()
	defer c.mu.Unlock()
	intent := c.intent.Load()
	status := network.RouterServiceStatus{Available: true, Configured: intent != nil}
	if intent != nil {
		status.ClientCount = len(intent.Clients)
		observed := c.runtime.State()
		status.RuntimeActive = observed.Active && !observed.RecoveryRequired
	}
	return status
}
