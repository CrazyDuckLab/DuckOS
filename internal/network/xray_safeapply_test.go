package network

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"reflect"
	"testing"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/safeapply"
	"github.com/CrazyDuckLab/DuckOS/internal/state"
	"github.com/CrazyDuckLab/DuckOS/internal/xray"
)

type recordedRouterControl struct {
	firewall          *syntheticGuardedFirewall
	current           *xray.RouterIntent
	fail              bool
	applies, restores int
}

func (r *recordedRouterControl) Preflight(context.Context, *xray.RouterIntent, *xray.RouterIntent) error {
	return nil
}
func (r *recordedRouterControl) Apply(_ context.Context, next *xray.RouterIntent) error {
	if err := verifyForwardGuard(r.firewall.live); err != nil {
		return errors.New("router apply was not protected by forwarding barrier")
	}
	r.applies++
	r.current = next
	if r.fail {
		r.fail = false
		return errors.New("runtime apply acknowledgement lost")
	}
	return nil
}
func (r *recordedRouterControl) Restore(_ context.Context, before *xray.RouterIntent) error {
	if err := verifyForwardGuard(r.firewall.live); err != nil {
		return errors.New("router recovery lacked forwarding barrier")
	}
	r.restores++
	r.current = before
	return nil
}
func (r *recordedRouterControl) Verify(_ context.Context, want *xray.RouterIntent) error {
	if !reflect.DeepEqual(r.current, want) {
		return errors.New("router desired/runtime mismatch")
	}
	return nil
}
func routerCandidate(t *testing.T, before json.RawMessage) json.RawMessage {
	t.Helper()
	c, err := Decode(before)
	if err != nil {
		t.Fatal(err)
	}
	var link Interface
	for _, i := range c.Interfaces {
		if i.Role == "lan" {
			link = i
			break
		}
	}
	p, err := netip.ParsePrefix(link.Addresses[0])
	if err != nil {
		t.Fatal(err)
	}
	source := netip.PrefixFrom(p.Addr().Next(), p.Addr().BitLen()).String()
	c.DNS.LeakProtection = &LeakProtection{Mode: LeakProtectionRedirect}
	c.XrayRouting = &xray.RouterIntent{Version: 1, IPv6Mode: "explicit-only", Outbounds: []xray.RouterOutbound{{ID: "edge", Protocol: "socks", Address: "10.0.2.2", Port: 1080}}, Clients: []xray.RouterClient{{ID: "device", InterfaceID: link.ID, Sources: []string{source}, DefaultOutbound: "edge", DNSResolver: "192.0.2.53", DNSOutbound: "edge", OnFailure: "fail-closed"}}}
	raw, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
func TestRouterSafeApplyRequiresRuntimeAndRecoversUnconfirmedState(t *testing.T) {
	dnsReadyMarkerPath = t.TempDir() + "/network-ready"
	defer func() { dnsReadyMarkerPath = StandardDNSReadyMarker }()
	for _, mode := range []string{"confirmed", "unconfirmed-restart", "apply-failed"} {
		t.Run(mode, func(t *testing.T) {
			adapter, before, _, daemon := managedRoutingFixture(t)
			next := routerCandidate(t, before)
			if err := adapter.Preflight(t.Context(), before, next); err == nil {
				t.Fatal("router policy was admitted without its runtime")
			}
			runtime := &recordedRouterControl{firewall: daemon.firewall, fail: mode == "apply-failed"}
			if err := adapter.AttachRouterService(runtime); err != nil {
				t.Fatal(err)
			}
			store, err := state.Open(PrivateTempDir(t), before, func(raw json.RawMessage) error { _, err := Decode(raw); return err })
			if err != nil {
				t.Fatal(err)
			}
			defer store.Close()
			controller, err := safeapply.Open(store, adapter)
			if err != nil {
				t.Fatal(err)
			}
			initial, _ := store.Snapshot()
			tx, err := controller.Apply(initial.Current.ID, next, "owner", "Xray router policy", 2*time.Minute)
			if mode == "apply-failed" {
				defer controller.Close()
				if err == nil || runtime.restores != 1 || runtime.current != nil {
					t.Fatal("failed runtime apply was not durably rolled back", err)
				}
				snapshot, _ := store.Snapshot()
				if snapshot.Pending != nil || snapshot.Current.ID != initial.Current.ID {
					t.Fatal("failed candidate advanced journal")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if runtime.applies != 1 || runtime.current == nil {
				t.Fatal("network apply did not converge router runtime")
			}
			if mode == "confirmed" {
				if err := controller.Confirm(tx.ID); err != nil {
					t.Fatal(err)
				}
				defer controller.Close()
			} else {
				if err := controller.Close(); err != nil {
					t.Fatal(err)
				}
				recovered, err := safeapply.Open(store, adapter)
				if err != nil {
					t.Fatal(err)
				}
				defer recovered.Close()
				if runtime.restores != 1 || runtime.current != nil {
					t.Fatal("lost confirmation/restart retained unconfirmed router intent")
				}
			}
			snapshot, _ := store.Snapshot()
			if snapshot.Pending != nil {
				t.Fatal("pending transaction survived completed outcome")
			}
		})
	}
}
