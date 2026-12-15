// firewall_bootstrap_test.go: boot-time firewall restore (F-5).
//
// The two-VM reboot witness drove this surface: the rendered
// inet/duckos table died with the kernel while the committed
// configuration survived, so every reboot left the management-plane
// input policy unenforced until the next Safe Apply. Bootstrap is the
// ownership-contract restore: absent table → the committed render is
// applied and read back; present table → untouched (an agent restart
// keeps the kernel state, and manual edits are unattributable — never
// overwritten).
package network

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// fakeRun records every nft invocation and replies from a script.
type fakeRun struct {
	calls   []string
	batches []string
	script  func(call int, args []string, batch string) (string, error)
}

func (f *fakeRun) run(_ context.Context, args []string, batch []byte) ([]byte, error) {
	f.calls = append(f.calls, strings.Join(args, " "))
	if len(args) > 0 && args[0] == "--file" {
		f.batches = append(f.batches, string(batch))
	}
	if f.script == nil {
		return []byte(`{"nftables":[]}`), nil
	}
	out, err := f.script(len(f.calls), args, string(batch))
	if err != nil {
		return nil, err
	}
	return []byte(out), nil
}

func newFakeFirewallHost(script func(call int, args []string, batch string) (string, error)) (*FirewallHost, *fakeRun) {
	f := &fakeRun{script: script}
	return &FirewallHost{run: f.run}, f
}

// captureAbsent mimics the post-boot kernel: the owned table is gone.
func captureAbsent(call int, args []string, batch string) (string, error) {
	if len(args) >= 2 && args[1] == "list" {
		return "", errorString("nft: No such file or directory")
	}
	return `{"nftables":[]}`, nil
}

type errorString string

func (e errorString) Error() string { return string(e) }

// committedConfig renders a real management-safe candidate: eth0 stays
// outside the managed set (the iifname != accept keeps the management
// plane reachable), the enrolled eth1/eth2 take the strict path.
func committedConfig(t *testing.T) Config {
	t.Helper()
	// The exact committed revision the two-VM witness saw absent after
	// reboot (duck-lab-b, 329b7570): eth1 management LAN + eth2
	// client LAN, eth0 stays outside the managed set.
	raw := json.RawMessage(`{"dns":{"records":null,"upstreams":null},"firewall":{"forwards":null,"masquerade":null,"rules":null},"interfaces":[{"acceptRA":false,"addresses":["198.51.100.21/24"],"dhcpClient":"none","id":"eth1","kind":"physical","management":true,"mtu":1500,"name":"eth1","role":"lan"},{"acceptRA":false,"addresses":["198.51.200.21/24"],"dhcpClient":"none","id":"eth2","kind":"physical","management":false,"mtu":1500,"name":"eth2","role":"lan"}],"routes":null,"version":1}`)
	cfg, err := Decode(raw)
	if err != nil {
		t.Fatalf("committed config decode: %v", err)
	}
	return cfg
}

func TestBootstrapRestoresAbsentTable(t *testing.T) {
	// Stateful kernel: the table is absent until the apply lands, then
	// the post-apply readback shows the restored table.
	lists := 0
	h, f := newFakeFirewallHost(func(call int, args []string, batch string) (string, error) {
		if len(args) >= 2 && args[1] == "list" {
			lists++
			if lists == 1 {
				return "", errorString("nft: No such file or directory")
			}
			return `{"nftables":[{"table":{"family":"inet","name":"duckos"}}]}`, nil
		}
		return `{"nftables":[]}`, nil
	})
	cfg := committedConfig(t)
	applied, after, err := h.Bootstrap(context.Background(), cfg)
	if err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	if !applied {
		t.Fatal("absent table must be restored")
	}
	if len(after.Objects) == 0 {
		t.Fatal("post-restore readback must be recorded")
	}
	// The batch reached the kernel exactly once, after --check.
	applies := 0
	for _, c := range f.calls {
		if strings.HasPrefix(c, "--file") && !strings.Contains(c, "check") {
			applies++
		}
	}
	if applies != 1 {
		t.Fatalf("expected exactly one apply batch, calls: %v", f.calls)
	}
	// The committed render must keep the management plane reachable:
	// the managed set is eth1/eth2 only, so the iifname != accept
	// excludes eth0.
	joined := strings.Join(f.batches, "\n")
	if !strings.Contains(joined, `iifname != { "eth1", "eth2" } accept`) {
		t.Fatalf("management accept missing from the restored batch: %s", joined)
	}
	if strings.Contains(joined, `"eth0"`) {
		t.Fatalf("eth0 must stay outside the managed set: %s", joined)
	}
}

func TestBootstrapSkipsPresentTable(t *testing.T) {
	// The table is present (agent restart keeps kernel state, or
	// unattributable manual state). Bootstrap must not mutate it.
	applied := false
	h, f := newFakeFirewallHost(func(call int, args []string, batch string) (string, error) {
		if len(args) >= 2 && args[1] == "list" {
			return `{"nftables":[{"table":{"family":"inet","name":"duckos"}}]}`, nil
		}
		// --check passes; the apply must never be reached.
		return `{"nftables":[]}`, nil
	})
	applied, _, err := h.Bootstrap(context.Background(), committedConfig(t))
	if err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	if applied {
		t.Fatal("present table must be left untouched")
	}
	if len(f.batches) != 0 {
		t.Fatalf("no batch may be applied over a present table, got %d", len(f.batches))
	}
}

func TestBootstrapSurfacesRestoreFailure(t *testing.T) {
	// The launcher is unreachable at boot: the failure must surface
	// (not a silent success), so the operator sees the absent-table
	// state through the observed surface until convergence.
	h, _ := newFakeFirewallHost(func(call int, args []string, batch string) (string, error) {
		if len(args) >= 2 && args[1] == "list" {
			return "", errorString("nft: No such file or directory")
		}
		if len(args) > 0 && args[0] == "--check" {
			return "", errorString("launcher unreachable")
		}
		return "", errorString("launcher unreachable")
	})
	_, _, err := h.Bootstrap(context.Background(), committedConfig(t))
	if err == nil {
		t.Fatal("restore failure must surface, never a silent success")
	}
}

func TestBootstrapRefusesDriftedActivationState(t *testing.T) {
	// The kernel reports an unexpected object count after the apply:
	// the activation state does not match intent and must be refused.
	lists := 0
	h, _ := newFakeFirewallHost(func(call int, args []string, batch string) (string, error) {
		if len(args) >= 2 && args[1] == "list" {
			lists++
			// Both captures report absence: the kernel accepted the
			// batch but the readback shows no table — the activation
			// state does not match the committed intent (the restore
			// must never claim success over a missing table).
			return "", errorString("nft: No such file or directory")
		}
		// --check and the apply batch pass.
		return `{"nftables":[]}`, nil
	})
	_, _, err := h.Bootstrap(context.Background(), committedConfig(t))
	if err == nil || !strings.Contains(err.Error(), "activation state") {
		t.Fatalf("expected activation-state refusal, got: %v", err)
	}
}
