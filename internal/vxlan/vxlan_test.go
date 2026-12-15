package vxlan

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
)

type fakeLauncher struct {
	added   []string
	deleted []string
	attach  []string
	fdb     []string
	showRaw string
	addErr  error
	// present models the kernel device table: VxlanShow returns an
	// explicit absence error for unknown names (UR-002 contract) and a
	// minimal non-empty document for created ones. An explicit showRaw
	// always wins (readback-comparison fixtures).
	present map[string]bool
}

func (f *fakeLauncher) VxlanAdd(_ context.Context, name string, _ int, _, _ string, _ int, _ string, _ int) error {
	if f.addErr != nil {
		return f.addErr
	}
	if f.present == nil {
		f.present = map[string]bool{}
	}
	f.present[name] = true
	f.added = append(f.added, name)
	return nil
}
func (f *fakeLauncher) VxlanDel(_ context.Context, name string) error {
	delete(f.present, name)
	f.deleted = append(f.deleted, name)
	return nil
}
func (f *fakeLauncher) VxlanAttach(_ context.Context, name, bridge string) error {
	f.attach = append(f.attach, name+"@"+bridge)
	return nil
}
func (f *fakeLauncher) VxlanDetach(_ context.Context, name string) error {
	f.attach = append(f.attach, name+"@detach")
	return nil
}
func (f *fakeLauncher) VxlanFDB(_ context.Context, name, mac, remote string) error {
	f.fdb = append(f.fdb, name+" "+mac+" "+remote)
	return nil
}
func (f *fakeLauncher) VxlanShow(_ context.Context, name string) (string, error) {
	if f.showRaw != "" {
		return f.showRaw, nil
	}
	if f.present[name] {
		return "[]", nil
	}
	return "", errors.New("no device")
}

func newPrivateMgr(t *testing.T) (*Manager, *fakeLauncher) {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	fake := &fakeLauncher{present: map[string]bool{}}
	return NewManager(dir, fake), fake
}

func TestConfigValidBounds(t *testing.T) {
	good := Config{SchemaVersion: 1, Links: []VxlanLink{{
		Name: "vxlan-a", VNI: 100, Local: "10.0.0.1", Remote: "10.0.0.2", Dev: "wan-a", MTU: 1450,
	}}}
	if err := good.Valid(); err != nil {
		t.Fatal(err)
	}
	// CA-005: the largest 24-bit VNI is valid; the model must accept
	// it and refuse 1<<24 exactly (the kernel rejects that value).
	if err := (Config{SchemaVersion: 1, Links: []VxlanLink{{
		Name: "vxlan-a", VNI: 1<<24 - 1, Local: "10.0.0.1", Dev: "w",
	}}}).Valid(); err != nil {
		t.Fatalf("VNI 16777215 must be valid: %v", err)
	}
	for name, cfg := range map[string]Config{
		"bad-schema":     {SchemaVersion: 9},
		"bad-name":       {SchemaVersion: 1, Links: []VxlanLink{{Name: "eth0", VNI: 1, Local: "10.0.0.1", Dev: "w"}}},
		"vni-zero":       {SchemaVersion: 1, Links: []VxlanLink{{Name: "vxlan-a", VNI: 0, Local: "10.0.0.1", Dev: "w"}}},
		"vni-overflow":   {SchemaVersion: 1, Links: []VxlanLink{{Name: "vxlan-a", VNI: 1<<24 + 1, Local: "10.0.0.1", Dev: "w"}}},
		"vni-overflow-2": {SchemaVersion: 1, Links: []VxlanLink{{Name: "vxlan-a", VNI: 1 << 24, Local: "10.0.0.1", Dev: "w"}}},
		"dup-device":     {SchemaVersion: 1, Links: []VxlanLink{{Name: "vxlan-a", VNI: 1, Local: "10.0.0.1", Dev: "w"}, {Name: "vxlan-a", VNI: 2, Local: "10.0.0.1", Dev: "w"}}},
		"bad-local":      {SchemaVersion: 1, Links: []VxlanLink{{Name: "vxlan-a", VNI: 1, Local: "nope", Dev: "w"}}},
		"family-mix":     {SchemaVersion: 1, Links: []VxlanLink{{Name: "vxlan-a", VNI: 1, Local: "10.0.0.1", Remote: "fd00::2", Dev: "w"}}},
		"self-remote":    {SchemaVersion: 1, Links: []VxlanLink{{Name: "vxlan-a", VNI: 1, Local: "10.0.0.1", Remote: "10.0.0.1", Dev: "w"}}},
		"mtu-too-small":  {SchemaVersion: 1, Links: []VxlanLink{{Name: "vxlan-a", VNI: 1, Local: "10.0.0.1", Dev: "w", MTU: 100}}},
		"bad-bridge":     {SchemaVersion: 1, Links: []VxlanLink{{Name: "vxlan-a", VNI: 1, Local: "10.0.0.1", Dev: "w", Bridge: "br/x"}}},
		"bad-fdb-remote": {SchemaVersion: 1, Links: []VxlanLink{{Name: "vxlan-a", VNI: 1, Local: "10.0.0.1", Dev: "w",
			FDB: []FDBEntry{{MAC: "aa:bb:cc:dd:ee:ff", Remote: "nope"}}}}},
	} {
		if err := cfg.Valid(); err == nil {
			t.Fatalf("%s must be refused", name)
		}
	}
}

func TestManagerApplyAddsAttachesAndFloods(t *testing.T) {
	m, fake := newPrivateMgr(t)
	cfg := Config{SchemaVersion: 1, Links: []VxlanLink{{
		Name: "vxlan-a", VNI: 100, Local: "10.200.10.1", Remote: "10.200.10.2",
		Dev: "wan-a", Bridge: "br-lan", MTU: 1450,
	}}}
	if err := m.Apply(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	if len(fake.added) != 1 || fake.added[0] != "vxlan-a" {
		t.Fatalf("added: %v", fake.added)
	}
	if len(fake.attach) != 1 || fake.attach[0] != "vxlan-a@br-lan" {
		t.Fatalf("attach: %v", fake.attach)
	}
	// Static remote → NO explicit all-zeros flood add: the kernel
	// installs the flood entry from the link's remote attribute, and a
	// second, differently-keyed entry duplicated every BUM frame
	// (two-VM witness: the same ARP request arrived twice with
	// identical timestamps). Explicit FDB pins stay authoritative.
	if len(fake.fdb) != 0 {
		t.Fatalf("fdb: %v", fake.fdb)
	}
	// An explicit all-zero pin duplicating the kernel's remote entry
	// must be refused at validation time.
	dupCfg := Config{SchemaVersion: 1, Links: []VxlanLink{{
		Name: "vxlan-dup", VNI: 101, Local: "10.200.10.1", Remote: "10.200.10.2",
		Dev: "wan-a", MTU: 1450,
		FDB: []FDBEntry{{MAC: "00:00:00:00:00:00", Remote: "10.200.10.2"}},
	}}}
	if err := m.Apply(context.Background(), dupCfg); err == nil {
		t.Fatal("explicit all-zero flood fdb duplicating the kernel remote entry must be refused")
	}
}

func TestManagerApplyDiffRemovesDeletedLinks(t *testing.T) {
	m, fake := newPrivateMgr(t)
	cfg1 := Config{SchemaVersion: 1, Links: []VxlanLink{
		{Name: "vxlan-a", VNI: 1, Local: "10.0.0.1", Dev: "w"},
		{Name: "vxlan-b", VNI: 2, Local: "10.0.0.1", Dev: "w"},
	}}
	if err := m.Apply(context.Background(), cfg1); err != nil {
		t.Fatal(err)
	}
	cfg2 := Config{SchemaVersion: 1, Links: []VxlanLink{
		{Name: "vxlan-a", VNI: 1, Local: "10.0.0.1", Dev: "w"},
	}}
	if err := m.Apply(context.Background(), cfg2); err != nil {
		t.Fatal(err)
	}
	if len(fake.deleted) != 1 || fake.deleted[0] != "vxlan-b" {
		t.Fatalf("deleted: %v", fake.deleted)
	}
	// vxlan-a must NOT be re-added (idempotent reconcile).
	count := 0
	for _, n := range fake.added {
		if n == "vxlan-a" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("vxlan-a re-added %d times; diff must be idempotent", count)
	}
}

func TestManagerApplyAddErrorLeavesJournalUnchanged(t *testing.T) {
	m, fake := newPrivateMgr(t)
	if err := m.Apply(context.Background(), Config{SchemaVersion: 1, Links: []VxlanLink{
		{Name: "vxlan-ok", VNI: 1, Local: "10.0.0.1", Dev: "w"},
	}}); err != nil {
		t.Fatal(err)
	}
	fake.addErr = errors.New("kernel refused")
	err := m.Apply(context.Background(), Config{SchemaVersion: 1, Links: []VxlanLink{
		{Name: "vxlan-ok", VNI: 1, Local: "10.0.0.1", Dev: "w"},
		{Name: "vxlan-new", VNI: 2, Local: "10.0.0.1", Dev: "w"},
	}})
	if err == nil || !strings.Contains(err.Error(), "kernel refused") {
		t.Fatalf("apply error must surface: %v", err)
	}
	stored, err := m.Desired()
	if err != nil {
		t.Fatal(err)
	}
	if len(stored.Links) != 1 {
		t.Fatalf("journal must keep the last fully-applied plan: %+v", stored)
	}
}

func TestManagerAntiLockoutUnderlay(t *testing.T) {
	m, _ := newPrivateMgr(t)
	m.MgmtInterfaces = func() []string { return []string{"mgmt0"} }
	err := m.Apply(context.Background(), Config{SchemaVersion: 1, Links: []VxlanLink{
		{Name: "vxlan-a", VNI: 1, Local: "10.0.0.1", Dev: "mgmt0"},
	}})
	if err == nil || !strings.Contains(err.Error(), "management") {
		t.Fatalf("management underlay must be refused: %v", err)
	}
}

func TestManagerSnapshotReadback(t *testing.T) {
	m, fake := newPrivateMgr(t)
	cfg := Config{SchemaVersion: 1, Links: []VxlanLink{{Name: "vxlan-a", VNI: 1, Local: "10.0.0.1", Dev: "w"}}}
	// The device must first become journal-owned: an unjournaled kernel
	// device is a conflict the manager refuses to touch (UR-002).
	if err := m.Apply(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	// The kernel readback then witnesses the live device for Snapshot.
	fake.showRaw = `{"ifname":"vxlan-a","mtu":1450,"linkinfo":{"info_kind":"vxlan"}}`
	st := m.Snapshot(context.Background())
	if len(st.Live) != 1 || !st.Live[0].Present {
		t.Fatalf("snapshot: %+v", st)
	}
}
