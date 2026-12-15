package main

// forward_guard_boot.go: the boot release of a leftover apply-guard
// chain (product gap — ReleaseForwardGuard existed but no caller
// reached it: after an interrupted/failed apply the duckos_apply_guard
// barrier stayed in the kernel, and every later Safe Apply's Capture
// refused with "reserved forwarding guard requires recovery" — the
// surface stayed bricked; live witness on duck-lab-b after the
// rollbackLocked sequences). At boot the prior transaction is dead:
// a barrier holding only drop rules is residue to clean (the release
// itself refuses a barrier with non-drop rules, so a live barrier is
// never torn down).
import (
	"context"
	"log"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/network"
)

func releaseForwardGuardOnBoot() {
	host, err := network.NewFirewallHost()
	if err != nil {
		log.Printf("forward guard boot release unavailable: %v", err)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := host.ReleaseForwardGuard(ctx); err != nil {
		// "not found" style refusals are the clean-table normal — the
		// release is best-effort residue cleanup; a refusal on a live
		// barrier surfaces for the operator.
		log.Printf("forward guard boot release: %v", err)
		return
	}
	log.Print("forward guard boot release: leftover duckos_apply_guard chain removed")
}
