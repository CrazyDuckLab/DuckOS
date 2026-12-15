package main

import (
	"context"
	"encoding/json"
	"log"
	"runtime"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/network"
)

// firewall_reconcile.go: boot-time firewall restore (two-VM finding F-5).
//
// The rendered inet/duckos table exists only as kernel state: a reboot
// wipes it while the committed configuration survives in the Agent's
// network journal. Before this reconcile nothing re-rendered the table
// at boot, so every reboot left the management-plane input policy
// unenforced and the VXLAN underlay closed until the next Safe Apply
// (witness: duck-lab-b, table absent 19h after boot while the config
// revision sat validly at 329b7570).
//
// Ownership semantics (unchanged contracts):
//   - absent table (the post-boot canonical empty) -> restore the
//     committed render once;
//   - present table -> untouched: an agent restart keeps the kernel
//     state, so a re-run never duplicates rules, and manual edits are
//     unattributable (never overwritten — the restore contract);
//   - the fresh-install bootstrap placeholder (actor=system,
//     reason=initialize) is skipped: its render carries no managed
//     interfaces and would blackhole the management plane;
//   - a restore failure is logged on every attempt; the operator sees
//     the still-absent table through the firewall observed surface
//     until the restore converges.
//
// The retry window matches the measured launcher bring-up (~+45s after
// boot; the vxlan boot reconcile carries the same budget).

const (
	fwReconcileAttempts = 30
	fwReconcileBackoff  = 3 * time.Second
)

// vxlanUnderlayHook is the late-bound underlay reinstall the managed
// routing adapter runs after every firewall-affecting apply (the
// re-rendered input chain carries no agent-owned rules). The
// composition root binds it once the vxlan manager exists.
var vxlanUnderlayHook func() error

// committedRevisionReader is the store surface the boot reconcile
// needs. *agent.NetworkService implements it in production; tests
// inject a deterministic fake without opening a journal.
type committedRevisionReader interface {
	CommittedRevision() (actor, reason string, config json.RawMessage, err error)
}

// bootstrapFunc restores the committed render; the production
// implementation is network.FirewallHost.Bootstrap.
type bootstrapFunc func(ctx context.Context, cfg network.Config) (applied bool, after network.NFTSnapshot, err error)

// firewallBootReconcile runs once per agent start, in a goroutine: it
// never delays agent readiness. current reads the committed revision
// through the network service's existing store handle (no second file
// lock on the journal).
func firewallBootReconcile(service committedRevisionReader) {
	if runtime.GOOS != "linux" {
		return
	}
	host, err := network.NewFirewallHost()
	if err != nil {
		log.Printf("firewall boot restore unavailable: %v", err)
		return
	}
	runFirewallBootReconcile(host.Bootstrap, service.CommittedRevision, time.Sleep)
}

// runFirewallBootReconcile is the platform-independent retry loop so
// the convergence logic is testable on every build host.
func runFirewallBootReconcile(bootstrap bootstrapFunc, committed func() (string, string, json.RawMessage, error), backoff func(time.Duration)) {
	var lastErr error
	for attempt := 0; attempt < fwReconcileAttempts; attempt++ {
		if attempt > 0 {
			backoff(fwReconcileBackoff)
		}
		actor, reason, raw, err := committed()
		if err != nil {
			lastErr = err
			log.Printf("firewall boot restore attempt %d/%d: committed state unavailable: %v", attempt+1, fwReconcileAttempts, err)
			continue
		}
		if actor == "system" && reason == "initialize" {
			log.Print("firewall boot restore: bootstrap placeholder has no committed firewall; nothing to restore")
			return
		}
		cfg, err := network.Decode(raw)
		if err != nil {
			// A corrupt journal is fail-closed: never interpreted as
			// an empty plan, never restored.
			lastErr = err
			log.Printf("firewall boot restore: committed configuration undecodable: %v", err)
			return
		}
		applied, _, err := bootstrap(context.Background(), cfg)
		if err == nil && !applied {
			// Table present: either an agent restart (kernel kept the
			// rendered state) or unattributable manual state. Both are
			// left exactly as found.
			log.Print("firewall boot restore: owned table present; left untouched (no duplication)")
			return
		}
		if err != nil {
			lastErr = err
			log.Printf("firewall boot restore attempt %d/%d failed: %v", attempt+1, fwReconcileAttempts, err)
			continue
		}
		log.Printf("firewall boot restore: committed render applied from revision (readback verified)")
		return
	}
	if lastErr != nil {
		log.Printf("firewall boot restore did not converge after %d attempts: %v; the input policy stays absent until the next Safe Apply", fwReconcileAttempts, lastErr)
	}
}
