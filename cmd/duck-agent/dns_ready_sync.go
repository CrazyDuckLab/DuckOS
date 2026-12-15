package main

// dns_ready_sync.go: the boot-time readiness-marker sync (the missing
// wiring — the docs contract promised /run/duckos-agent/network-ready,
// the unit's ConditionPathExists consumes it, and no code produced it;
// live witness: an enabled duck-dnsmasq skipped its start ("unmet
// condition") after every enable, and the DHCP chain converged into
// "DNS service did not reach requested lifecycle state").
//
// The journaled configuration is the serving truth: the marker reflects
// the committed configuration's rendered DNS/DHCP plan regardless of
// the network service's admission state — a recovery-required journal
// still serves the last-known durable configuration.

import (
	"context"
	"encoding/json"
	"log"
	"os"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/network"
)

func syncDNSReadyMarkerOnBoot() {
	raw, err := readNetworkJournalCurrent()
	if err != nil {
		// No journal (fresh install) or unreadable: no marker, no serve.
		if syncErr := network.SyncDNSReadyMarker(false, ""); syncErr != nil {
			log.Printf("dns ready marker boot sync: %v", syncErr)
		}
		return
	}
	cfg, err := network.Decode(raw)
	if err != nil {
		log.Printf("dns ready marker boot sync: committed configuration undecodable: %v", err)
		return
	}
	plan, err := network.Render(cfg)
	if err != nil {
		log.Printf("dns ready marker boot sync: render failed: %v", err)
		return
	}
	if err := network.SyncDNSReadyMarker(plan.DNSMasq != "", "boot"); err != nil {
		log.Printf("dns ready marker boot sync: %v", err)
		return
	}
	log.Printf("dns ready marker boot sync: marker %s", map[bool]string{true: "created", false: "removed"}[plan.DNSMasq != ""])
}

// readNetworkJournalCurrent peeks the agent's network journal without
// taking its writer lock (a read-only view of payload.current.config).
func readNetworkJournalCurrent() (json.RawMessage, error) {
	raw, err := os.ReadFile("/var/lib/duckos-agent/network/state.json")
	if err != nil {
		return nil, err
	}
	var envelope struct {
		Payload struct {
			Current struct {
				Config json.RawMessage `json:"config"`
			} `json:"current"`
		} `json:"payload"`
	}
	if json.Unmarshal(raw, &envelope) != nil {
		return nil, os.ErrInvalid
	}
	if len(envelope.Payload.Current.Config) == 0 {
		return nil, os.ErrNotExist
	}
	return envelope.Payload.Current.Config, nil
}

// bootDNSActivation starts (or stops/disables) the duck-dnsmasq unit
// from the journaled configuration at boot — the same convergence the
// confirmed applies run. The systemd condition race is gone from the
// unit; the agent is the sole activator (live witness: an enabled unit
// stayed inactive after reboot because the unit's ConditionPathExists
// raced the agent's marker — Type=simple makes the agent "active"
// before its startup completes).
func bootDNSActivation() {
	serve := false
	var candidate network.Config
	if raw, err := readNetworkJournalCurrent(); err == nil {
		if cfg, dErr := network.Decode(raw); dErr == nil {
			if plan, rErr := network.Render(cfg); rErr == nil {
				serve = plan.DNSMasq != ""
			}
			candidate = cfg
		}
	}
	// The bindability gate rides the boot activation too: a foreign
	// listener on :53/:67 (a distro dnsmasq stub enabled at boot — live
	// witness on duck-lab-b) would crash-loop our unit into a failed
	// state and leave the journal recovery-required. The honest boot
	// outcome is a logged skip: the unit stays down, the journal stays
	// clean, and the operator frees the port.
	if serve {
		if err := network.CheckDNSMasqBindability(context.Background(), candidate); err != nil {
			log.Printf("dns boot activation skipped: %v", err)
			return
		}
	}
	host, err := network.NewDNSServiceHost()
	if err != nil {
		log.Printf("dns boot activation: service host unavailable: %v", err)
		return
	}
	conv := network.NewDNSServiceConverger(host)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if err := conv.RestartAfterConfigSwap(ctx, serve); err != nil {
		log.Printf("dns boot activation (serve=%t): %v", serve, err)
		return
	}
	log.Printf("dns boot activation: converged (serve=%t)", serve)
}
