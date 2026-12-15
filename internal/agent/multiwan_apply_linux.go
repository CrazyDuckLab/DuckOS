//go:build linux

package agent

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/multiwan"
	"github.com/CrazyDuckLab/DuckOS/internal/routelaunch"
)

// MultiWANRouteApplier programs a group's private policy table with
// the selected member's default route and the group's selector rule.
// The main table stays owned by the managed routing intent: the
// applier only ever writes into the table id the group declares, and
// only through the scoped duck-route-launcher (CAP_NET_ADMIN, closed
// operation allowlist). A direct-exec fallback exists for netns test
// harnesses; production always wires the launcher.
type MultiWANRouteApplier struct {
	// Launcher is the scoped privileged transport. When nil the
	// applier falls back to direct ip(8) execution, which only
	// root-owned test harnesses can perform.
	Launcher *routelaunch.Client
	// IPBinary overrides the ip binary path (tests). Empty resolves
	// to the fixed production path.
	IPBinary string
	// Run overrides command execution (tests, netns harnesses).
	// Nil uses the production exec path with the fixed binary.
	Run func(ctx context.Context, args []string) ([]byte, error)
}

// ErrTableUnowned is returned when a group does not declare a private
// table; programming the main table from the monitor is never allowed.
var ErrTableUnowned = errors.New("multiwan: group does not declare an owned private routing table")

// SelectorPriorityBase is the policy-rule priority band the applier
// uses for group selectors: the table offset inside the owned range
// keeps priorities unique, deterministic and inside the managed
// ADR-0012 band 20000-21998.
const SelectorPriorityBase = 20000

func (a MultiWANRouteApplier) ip(ctx context.Context, args ...string) ([]byte, error) {
	if runtime.GOOS != "linux" {
		return nil, errors.New("multiwan: route programming requires Linux")
	}
	if a.Run != nil {
		return a.Run(ctx, args)
	}
	binary := a.IPBinary
	if binary == "" {
		binary = "/usr/sbin/ip"
	}
	ctx2, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx2, binary, args...)
	cmd.Env = []string{"PATH=/usr/sbin:/usr/bin", "LANG=C", "LC_ALL=C"}
	out, err := cmd.CombinedOutput()
	if err != nil {
		reason := strings.TrimSpace(string(out))
		if len(reason) > 200 {
			reason = reason[:200]
		}
		return out, fmt.Errorf("multiwan: ip %s failed: %s", strings.Join(args, " "), reason)
	}
	return out, nil
}

// launcherMode reports whether the scoped launcher owns mutations.
func (a MultiWANRouteApplier) launcherMode() bool { return a.Launcher != nil && a.Run == nil }

// rulePriority derives the deterministic rule priority of a group.
func rulePriority(g multiwan.Group) int { return SelectorPriorityBase + g.Table%1000 }

// Apply programs the group's private table with the selected member
// and removes the other members' defaults from the same table so the
// selection is deterministic. The selector rule is kept in step and
// the readback must prove the committed default route.
func (a MultiWANRouteApplier) Apply(ctx context.Context, g multiwan.Group, sel multiwan.Selection) error {
	if g.Table <= 0 {
		return ErrTableUnowned
	}
	var selected multiwan.Member
	found := false
	for _, m := range g.Members {
		if m.ID == sel.MemberID {
			selected, found = m, true
			break
		}
	}
	if !found {
		return errors.New("multiwan: selection does not reference a group member")
	}
	routeTail := []string{"default"}
	if selected.Gateway != "" {
		routeTail = append(routeTail, "via", selected.Gateway)
	}
	routeTail = append(routeTail, "metric", "100", "dev", selected.InterfaceID)

	// Failover members must leave no stale defaults in the table.
	stale := make([][]string, 0, len(g.Members))
	for _, m := range g.Members {
		if m.ID == sel.MemberID {
			continue
		}
		stale = append(stale, []string{"default", "dev", m.InterfaceID})
	}
	if a.launcherMode() {
		if err := a.Launcher.RouteReplace(ctx, g.Table, routeTail...); err != nil {
			return err
		}
		for _, tail := range stale {
			// Removing an absent route is not an error.
			_ = a.Launcher.RouteDel(ctx, g.Table, tail...)
		}
		if err := a.syncSelectorRule(ctx, g); err != nil {
			return err
		}
		return a.verify(ctx, g, selected)
	}
	args := append([]string{"route", "replace", "table", fmt.Sprint(g.Table)}, routeTail...)
	if _, err := a.ip(ctx, args...); err != nil {
		return err
	}
	for _, tail := range stale {
		delArgs := append([]string{"route", "del", "table", fmt.Sprint(g.Table)}, tail...)
		_, _ = a.ip(ctx, delArgs...)
	}
	if a.Run != nil && g.Selector != "" {
		if _, err := a.ip(ctx, "rule", "add", "from", g.Selector, "lookup", fmt.Sprint(g.Table), "priority", fmt.Sprint(rulePriority(g))); err != nil {
			return err
		}
	}
	return nil
}

// syncSelectorRule keeps the group's traffic-binding rule in step
// with the configuration: installed when a selector is declared at
// the deterministic priority, removed when it is not.
func (a MultiWANRouteApplier) syncSelectorRule(ctx context.Context, g multiwan.Group) error {
	prio := rulePriority(g)
	if g.Selector == "" {
		return a.Launcher.RuleDel(ctx, g.Table, prio, "")
	}
	return a.Launcher.RuleAdd(ctx, g.Table, prio, g.Selector)
}

// verify proves the committed selection: the private table must carry
// the selected member's default route.
func (a MultiWANRouteApplier) verify(ctx context.Context, g multiwan.Group, selected multiwan.Member) error {
	out, err := a.Launcher.RouteShow(ctx, g.Table)
	if err != nil {
		return fmt.Errorf("multiwan: route readback failed: %w", err)
	}
	if !strings.Contains(out, "default") || !strings.Contains(out, selected.InterfaceID) {
		return fmt.Errorf("multiwan: route readback does not prove the selected member %s", selected.InterfaceID)
	}
	return nil
}
