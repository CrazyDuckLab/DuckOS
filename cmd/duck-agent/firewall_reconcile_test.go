// firewall_reconcile_test.go: the boot firewall restore loop (F-5).
//
// Convergence contract driven by the two-VM reboot witness: a valid
// committed revision with the launcher unavailable retries until the
// launcher window closes; the fresh-install bootstrap placeholder is
// skipped (its render would blackhole the management plane); a present
// table is never re-applied (agent restart, no duplication); a failing
// restore surfaces on every attempt and the final non-convergence is
// logged, never a silent success.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/network"
)

const committedRaw = `{"dns":{"records":null,"upstreams":null},"firewall":{"forwards":null,"masquerade":null,"rules":null},"interfaces":[{"acceptRA":false,"addresses":["198.51.100.21/24"],"dhcpClient":"none","id":"eth1","kind":"physical","management":true,"mtu":1500,"name":"eth1","role":"lan"},{"acceptRA":false,"addresses":["198.51.200.21/24"],"dhcpClient":"none","id":"eth2","kind":"physical","management":false,"mtu":1500,"name":"eth2","role":"lan"}],"routes":null,"version":1}`

const placeholderRaw = `{"dns":{"records":null,"upstreams":null},"firewall":{"forwards":null,"masquerade":null,"rules":null},"interfaces":[],"routes":null,"version":1}`

type fakeRevisionReader struct {
	actor, reason string
	raw           json.RawMessage
	err           error
}

func (f *fakeRevisionReader) CommittedRevision() (string, string, json.RawMessage, error) {
	if f.err != nil {
		return "", "", nil, f.err
	}
	return f.actor, f.reason, f.raw, nil
}

func instantBackoff(time.Duration) {}

// TestBootRestoreConvergesAfterLauncherWindow: the launcher is
// unreachable for the first attempts (boot bring-up), then the restore
// succeeds — the loop must retry, not give up, and stop on convergence.
func TestBootRestoreConvergesAfterLauncherWindow(t *testing.T) {
	attempts := 0
	bootstrap := func(ctx context.Context, cfg network.Config) (bool, network.NFTSnapshot, error) {
		attempts++
		if attempts < 12 {
			return false, network.NFTSnapshot{}, errors.New("nft launcher is unreachable")
		}
		return true, network.NFTSnapshot{}, nil
	}
	runFirewallBootReconcile(bootstrap,
		(&fakeRevisionReader{actor: "owner", reason: "network.apply", raw: json.RawMessage(committedRaw)}).CommittedRevision,
		instantBackoff)
	if attempts != 12 {
		t.Fatalf("restore must stop at convergence, attempts=%d", attempts)
	}
}

// TestBootRestoreSkipsBootstrapPlaceholder: a fresh install has no
// committed firewall — restoring the placeholder's render would
// install an input chain with no managed-interface accept and lock the
// management plane out.
func TestBootRestoreSkipsBootstrapPlaceholder(t *testing.T) {
	called := false
	bootstrap := func(ctx context.Context, cfg network.Config) (bool, network.NFTSnapshot, error) {
		called = true
		return false, network.NFTSnapshot{}, nil
	}
	runFirewallBootReconcile(bootstrap,
		(&fakeRevisionReader{actor: "system", reason: "initialize", raw: json.RawMessage(placeholderRaw)}).CommittedRevision,
		instantBackoff)
	if called {
		t.Fatal("the bootstrap placeholder must never be restored")
	}
}

// TestBootRestoreNoDuplicationOnAgentRestart: the kernel kept the
// rendered table (agent restart, not a reboot) — the reconcile must
// stop without applying anything.
func TestBootRestoreNoDuplicationOnAgentRestart(t *testing.T) {
	applies := 0
	bootstrap := func(ctx context.Context, cfg network.Config) (bool, network.NFTSnapshot, error) {
		applies++
		// applied=false: the table was present; Bootstrap left it
		// untouched (the restore contract).
		return false, network.NFTSnapshot{}, nil
	}
	runFirewallBootReconcile(bootstrap,
		(&fakeRevisionReader{actor: "owner", reason: "network.apply", raw: json.RawMessage(committedRaw)}).CommittedRevision,
		instantBackoff)
	if applies != 1 {
		t.Fatalf("a present table must be probed exactly once (no re-apply), applies=%d", applies)
	}
}

// TestBootRestoreDoesNotConvergeOnPermanentFailure: a corrupt/failed
// apply never becomes a silent success; the loop surfaces each attempt
// and exits with the honest non-convergence log.
func TestBootRestoreDoesNotConvergeOnPermanentFailure(t *testing.T) {
	attempts := 0
	bootstrap := func(ctx context.Context, cfg network.Config) (bool, network.NFTSnapshot, error) {
		attempts++
		return false, network.NFTSnapshot{}, errors.New("restore outcome uncertain")
	}
	runFirewallBootReconcile(bootstrap,
		(&fakeRevisionReader{actor: "owner", reason: "network.apply", raw: json.RawMessage(committedRaw)}).CommittedRevision,
		instantBackoff)
	if attempts != fwReconcileAttempts {
		t.Fatalf("permanent failure must exhaust the window, attempts=%d", attempts)
	}
}
