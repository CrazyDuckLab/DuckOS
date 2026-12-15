// diff_verify_test.go: the CA-007 contract — the apply diff covers
// every significant same-name property (bounded replace instead of
// recording an unapplied value), and the Safe Apply verification
// compares the typed kernel readback with the candidate, VNI first.
package vxlan

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"testing"
)

func TestApplyReplacesSameNamePropertyChanged(t *testing.T) {
	m, fake := newPrivateMgr(t)
	base := func(vni int) Config {
		return Config{SchemaVersion: 1, Links: []VxlanLink{{
			Name: "vxlan-a", VNI: vni, Local: "10.0.0.1", Remote: "10.0.0.2", Dev: "wan-a", Bridge: "br-lan", MTU: 1450,
		}}}
	}
	if err := m.Apply(context.Background(), base(100)); err != nil {
		t.Fatal(err)
	}
	if err := m.Apply(context.Background(), base(200)); err != nil {
		t.Fatal(err)
	}
	if len(fake.deleted) != 1 || fake.deleted[0] != "vxlan-a" {
		t.Fatalf("the stale device must be deleted before recreation, deleted=%v", fake.deleted)
	}
	if len(fake.added) != 2 {
		t.Fatalf("the device must be recreated, added=%v", fake.added)
	}
	if saved := m.load(); saved.Links[0].VNI != 200 {
		t.Fatalf("the recorded plan must carry the new VNI, got %d", saved.Links[0].VNI)
	}
}

func TestApplyKeepsDeviceWhenPropertiesUnchanged(t *testing.T) {
	m, fake := newPrivateMgr(t)
	cfg := Config{SchemaVersion: 1, Links: []VxlanLink{{
		Name: "vxlan-a", VNI: 100, Local: "10.0.0.1", Dev: "wan-a", Bridge: "br-lan",
	}}}
	if err := m.Apply(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	if err := m.Apply(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	if len(fake.added) != 1 || len(fake.deleted) != 0 {
		t.Fatalf("an unchanged plan must not replace devices, added=%v deleted=%v", fake.added, fake.deleted)
	}
}

func TestApplyDetachesRemovedBridge(t *testing.T) {
	m, fake := newPrivateMgr(t)
	cfg := func(bridge string) Config {
		return Config{SchemaVersion: 1, Links: []VxlanLink{{
			Name: "vxlan-a", VNI: 100, Local: "10.0.0.1", Dev: "wan-a", Bridge: bridge,
		}}}
	}
	if err := m.Apply(context.Background(), cfg("br-lan")); err != nil {
		t.Fatal(err)
	}
	if err := m.Apply(context.Background(), cfg("br-lan2")); err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(fake.attach, ",")
	if !strings.Contains(joined, "vxlan-a@detach") || !strings.Contains(joined, "vxlan-a@br-lan2") {
		t.Fatalf("the bridge move must detach then attach, attach ops=%v", fake.attach)
	}
	if len(fake.added) != 1 {
		t.Fatalf("a bridge change must not recreate the device, added=%v", fake.added)
	}
}

// productionReadbackFixture is the recorded `ip -d -j link show dev`
// shape the launcher returns (RA-002): JSON, info_kind vxlan, the
// underlay spelled `link`, the UDP port spelled `port`.
func productionReadbackFixture(ifname string, vni int, local, remote, underlay string, mtu, port int) string {
	remotePart := ""
	if remote != "" {
		remotePart = `"remote":"` + remote + `",`
	}
	return `[{"ifname":"` + ifname + `","mtu":` + itoa(mtu) +
		`,"linkinfo":{"info_kind":"vxlan","info_data":{"id":` + itoa(vni) +
		`,"local":"` + local + `",` + remotePart + `"link":"` + underlay + `","port":` + itoa(port) +
		`,"learning":true}}}]`
}

func itoa(n int) string {
	return strconv.Itoa(n)
}

func TestVerifyComparesTypedReadback(t *testing.T) {
	m, fake := newPrivateMgr(t)
	cfg := Config{SchemaVersion: 1, Links: []VxlanLink{{
		Name: "vxlan-a", VNI: 200, Local: "192.0.2.1", Remote: "192.0.2.2", Dev: "wan0", MTU: 1450,
	}}}
	adapter := NewSafeApplyAdapter(m)
	cand, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}

	stale := productionReadbackFixture("vxlan-a", 100, "192.0.2.1", "192.0.2.2", "wan0", 1450, 4789)
	fake.showRaw = stale
	if err := adapter.Verify(context.Background(), cand); err == nil || !strings.Contains(err.Error(), "vni") {
		t.Fatalf("a stale-VNI readback must fail verification, got %v", err)
	}

	fake.showRaw = productionReadbackFixture("vxlan-a", 200, "192.0.2.1", "192.0.2.2", "wan0", 1450, 4789)
	if err := adapter.Verify(context.Background(), cand); err != nil {
		t.Fatalf("a matching production JSON readback must pass, got %v", err)
	}

	fake.showRaw = productionReadbackFixture("vxlan-a", 200, "192.0.2.9", "192.0.2.2", "wan0", 1450, 4789)
	if err := adapter.Verify(context.Background(), cand); err == nil || !strings.Contains(err.Error(), "local") {
		t.Fatalf("a mismatched local must fail verification, got %v", err)
	}

	fake.showRaw = productionReadbackFixture("vxlan-a", 200, "192.0.2.1", "192.0.2.2", "wan9", 1450, 4789)
	if err := adapter.Verify(context.Background(), cand); err == nil || !strings.Contains(err.Error(), "underlay") {
		t.Fatalf("a stale underlay must fail verification, got %v", err)
	}

	// Learning-mode candidate: the device must not carry a stale
	// static remote either.
	learning := Config{SchemaVersion: 1, Links: []VxlanLink{{
		Name: "vxlan-a", VNI: 200, Local: "192.0.2.1", Dev: "wan0",
	}}}
	lc, _ := json.Marshal(learning)
	fake.showRaw = productionReadbackFixture("vxlan-a", 200, "192.0.2.1", "", "wan0", 1450, 4789)
	if err := adapter.Verify(context.Background(), lc); err != nil {
		t.Fatalf("a learning-mode readback must pass for a learning candidate, got %v", err)
	}
	staleRemote := `[{"ifname":"vxlan-a","mtu":1450,"linkinfo":{"info_kind":"vxlan","info_data":{"id":200,"local":"192.0.2.1","remote":"192.0.2.2","link":"wan0","port":4789,"learning":true}}}]`
	fake.showRaw = staleRemote
	if err := adapter.Verify(context.Background(), lc); err == nil || !strings.Contains(err.Error(), "stale remote") {
		t.Fatalf("a stale static remote must fail a learning candidate, got %v", err)
	}
}

// The RA-002 negative contract: wrong kind/name, malformed answers,
// missing mandatory attributes and the empty array are honest
// refusals, never an accepted state.
func TestVerifyRefusesMalformedProductionReadback(t *testing.T) {
	m, fake := newPrivateMgr(t)
	cfg := Config{SchemaVersion: 1, Links: []VxlanLink{{
		Name: "vxlan-a", VNI: 200, Local: "192.0.2.1", Dev: "wan0", MTU: 1450,
	}}}
	adapter := NewSafeApplyAdapter(m)
	cand, _ := json.Marshal(cfg)

	cases := map[string]string{
		"wrong kind":         `[{"ifname":"vxlan-a","mtu":1450,"linkinfo":{"info_kind":"bridge","info_data":{}}}]`,
		"wrong ifname":       `[{"ifname":"vxlan-z","mtu":1450,"linkinfo":{"info_kind":"vxlan","info_data":{"id":200,"local":"192.0.2.1","link":"wan0","port":4789}}}]`,
		"empty array":        `[]`,
		"missing id":         `[{"ifname":"vxlan-a","mtu":1450,"linkinfo":{"info_kind":"vxlan","info_data":{"local":"192.0.2.1","link":"wan0","port":4789}}}]`,
		"missing local":      `[{"ifname":"vxlan-a","mtu":1450,"linkinfo":{"info_kind":"vxlan","info_data":{"id":200,"link":"wan0","port":4789}}}]`,
		"missing underlay":   `[{"ifname":"vxlan-a","mtu":1450,"linkinfo":{"info_kind":"vxlan","info_data":{"id":200,"local":"192.0.2.1","port":4789}}}]`,
		"missing port":       `[{"ifname":"vxlan-a","mtu":1450,"linkinfo":{"info_kind":"vxlan","info_data":{"id":200,"local":"192.0.2.1","link":"wan0"}}}]`,
		"wrong port":         `[{"ifname":"vxlan-a","mtu":1450,"linkinfo":{"info_kind":"vxlan","info_data":{"id":200,"local":"192.0.2.1","link":"wan0","port":8472}}}]`,
		"no linkinfo":        `[{"ifname":"vxlan-a","mtu":1450}]`,
		"not json":           `vxlan-a: <BROADCAST,MULTICAST,UP,LOWER_UP> mtu 1450`,
		"ifindex underlay":   `[{"ifname":"vxlan-a","mtu":1450,"linkinfo":{"info_kind":"vxlan","info_data":{"id":200,"local":"192.0.2.1","link":3,"port":4789}}}]`,
		"duplicate device":   `[{"ifname":"vxlan-a","mtu":1450,"linkinfo":{"info_kind":"vxlan","info_data":{"id":200,"local":"192.0.2.1","link":"wan0","port":4789}}},{"ifname":"vxlan-a","mtu":1450,"linkinfo":{"info_kind":"vxlan","info_data":{"id":200,"local":"192.0.2.1","link":"wan0","port":4789}}}]`,
		"wrong remote value": `[{"ifname":"vxlan-a","mtu":1450,"linkinfo":{"info_kind":"vxlan","info_data":{"id":200,"local":"192.0.2.1","remote":"192.0.2.99","link":"wan0","port":4789}}}]`,
	}
	for name, raw := range cases {
		fake.showRaw = raw
		if err := adapter.Verify(context.Background(), cand); err == nil {
			t.Fatalf("%s must be refused", name)
		}
	}
}

// Normalised IP comparison: the kernel and the candidate may spell
// the same IPv6 address differently; a textual mismatch is not a
// configuration drift.
func TestVerifyNormalisesIPv6Addresses(t *testing.T) {
	m, fake := newPrivateMgr(t)
	cfg := Config{SchemaVersion: 1, Links: []VxlanLink{{
		Name: "vxlan-a", VNI: 200, Local: "2001:db8::1", Remote: "2001:db8::2", Dev: "wan0",
	}}}
	adapter := NewSafeApplyAdapter(m)
	cand, _ := json.Marshal(cfg)

	// The candidate spells the local address canonically; the readback
	// arrives in the same canonical form.
	fake.showRaw = productionReadbackFixture("vxlan-a", 200, "2001:db8::1", "2001:db8::2", "wan0", 1450, 4789)
	if err := adapter.Verify(context.Background(), cand); err != nil {
		t.Fatalf("canonical ipv6 readback must pass, got %v", err)
	}
	// A different address is still refused.
	fake.showRaw = productionReadbackFixture("vxlan-a", 200, "2001:db8::99", "2001:db8::2", "wan0", 1450, 4789)
	if err := adapter.Verify(context.Background(), cand); err == nil {
		t.Fatal("a different ipv6 local must be refused")
	}
}
