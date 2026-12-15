package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/CrazyDuckLab/DuckOS/internal/nftlaunch"
	"github.com/CrazyDuckLab/DuckOS/internal/vxlan"
)

// underlayHookMu serializes every delete+add cycle: the boot reconcile
// and the post-apply hook run in separate goroutines and the launcher
// socket serializes individual ops, not the pair — two concurrent
// cycles both read "no rules" and each added its own accept (live
// witness: duck-lab-a carried two identical underlay accepts).
var underlayHookMu sync.Mutex

// vxlanUnderlayComment marks rules the VXLAN surface owns inside the
// rendered input chain (identified for re-install by this comment).
const vxlanUnderlayComment = "vxlan underlay"

// vxlanUnderlayFirewall returns the hook that opens the VXLAN
// underlay port on every underlay device in the applied plan.
//
// Packet-path evidence (two-VM witness): the encapsulated packets left
// A and arrived on B, but the rendered inet duckos input chain has a
// drop policy and no accept for the underlay port — decapsulation
// never happened and both neighbors stayed FAILED. A dedicated helper
// chain does NOT protect the packet: an accept verdict in one base
// chain does not shield it from another base chain's drop (empirically
// confirmed — the helper chain's counter grew while the vxlan device
// stayed silent). The accepts must live in the rendered input chain
// itself: the hook deletes rules marked with the underlay comment and
// appends fresh ones on every apply/reconcile (the launcher allowlist
// carries add only; the handle-based delete prevents duplication).
func vxlanUnderlayFirewall(manager *vxlan.Manager, client *nftlaunch.Client) func(cfg vxlan.Config) error {
	return func(cfg vxlan.Config) error {
		underlayHookMu.Lock()
		defer underlayHookMu.Unlock()
		if len(cfg.Links) == 0 {
			// An empty plan (fresh install: the journal was wiped with
			// the state dir) has no underlay ports to open — and an
			// empty insert batch would refuse at the launcher.
			return nil
		}
		if client == nil || !client.Available() {
			return fmt.Errorf("vxlan: nft launcher is unavailable; the underlay port cannot be opened")
		}
		if err := deleteUnderlayRules(client); err != nil {
			return err
		}
		return client.Apply([]byte(buildUnderlayInserts(cfg)))
	}
}

// buildUnderlayInserts renders head-inserts for each applied link.
func buildUnderlayInserts(cfg vxlan.Config) string {
	var b strings.Builder
	for _, l := range cfg.Links {
		port := l.DstPort
		if port == 0 {
			port = 4789 // the VXLAN default the device render uses for an omitted dstPort
		}
		dev := strings.ReplaceAll(l.Dev, `"`, "")
		b.WriteString(fmt.Sprintf(
			"add rule inet duckos input iifname %q udp dport %d counter accept comment %q\n",
			dev, port, vxlanUnderlayComment+" "+l.Name,
		))
	}
	return b.String()
}

// deleteUnderlayRules removes previously installed underlay accepts
// (matched by the comment marker) so re-apply does not duplicate them.
// The launcher passes the raw `nft --json list table` shape through:
// rules live at nftables[].rule (live witness: parsing a "rules" top
// level found nothing, so every hook cycle re-added and duplicates
// accumulated across restarts).
func deleteUnderlayRules(client *nftlaunch.Client) error {
	raw, err := client.ListTableJSON("inet", "duckos")
	if err != nil {
		return err
	}
	var doc struct {
		Nftables []struct {
			Rule *struct {
				Handle  uint64 `json:"handle"`
				Chain   string `json:"chain"`
				Comment string `json:"comment,omitempty"`
			} `json:"rule"`
		} `json:"nftables"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return err
	}
	for _, entry := range doc.Nftables {
		r := entry.Rule
		if r == nil || r.Chain != "input" {
			continue
		}
		if strings.Contains(r.Comment, vxlanUnderlayComment) {
			if err := client.Apply([]byte(fmt.Sprintf(
				"delete rule inet duckos input handle %d\n", r.Handle))); err != nil {
				return err
			}
		}
	}
	return nil
}
