//go:build linux

// ppp_control_linux.go: systemd/xl2tpd convergence for the DuckOS
// PPP dialer channel. Every invocation is a bounded, fixed-argument
// systemctl call — no shell, no interpolated user input beyond the
// unit names the renderer itself produced (validated by
// validatePPPPlan before the artifacts are admitted).
package network

import (
	"context"

	"fmt"
	"os/exec"
	"sort"
	"strings"
	"time"
)

// SystemdPPPController reconciles units via systemctl. Calls are
// individually timeout-bounded so a wedged systemd never pins a
// Safe Apply past the adapter's own stage timeout.
type SystemdPPPController struct {
	// Timeout bounds each systemctl invocation (default 20s).
	Timeout time.Duration
	// Run overrides systemctl execution (tests). Nil uses the
	// production exec path.
	Run func(ctx context.Context, args ...string) error
	// DevicePresent overrides the ppp device probe (tests). Nil
	// uses the production ip link readback.
	DevicePresent func(device string) bool
	// UnitStatus overrides the systemctl is-active readback
	// (tests). Nil uses the production exec path; the returned
	// state string must be "active" for a passing check.
	UnitStatus func(unit string) (string, error)
}

func NewSystemdPPPController() *SystemdPPPController {
	return &SystemdPPPController{Timeout: 20 * time.Second}
}

// pppServices derives the unit names a rendered artifact set
// requires: per-provider pppd services plus the shared xl2tpd daemon
// when any LAC definition is present.
func pppServices(next map[string]string) ([]string, bool) {
	services := []string{}
	xl2tpd := false
	for name := range next {
		switch {
		case strings.HasSuffix(name, ".service"):
			services = append(services, name)
		case strings.HasSuffix(name, ".xl2tpd"):
			xl2tpd = true
		}
	}
	sort.Strings(services)
	return services, xl2tpd
}

func (c *SystemdPPPController) run(ctx context.Context, args ...string) error {
	if c.Run != nil {
		return c.Run(ctx, args...)
	}
	t := c.Timeout
	if t <= 0 {
		t = 20 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, t)
	defer cancel()
	out, err := exec.CommandContext(ctx, "systemctl", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("systemctl %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}

func (c *SystemdPPPController) Reconcile(ctx context.Context, before, next map[string]string) error {
	nextServices, nextXl2tpd := pppServices(next)
	beforeServices, _ := pppServices(before)
	nextSet := map[string]bool{}
	for _, s := range nextServices {
		nextSet[s] = true
	}
	for _, s := range beforeServices {
		if !nextSet[s] {
			// A removed provider's unit is disabled and stopped;
			// a missing unit is not an error on this path.
			if err := c.run(ctx, "disable", "--now", s); err != nil {
				return err
			}
		}
	}
	if len(nextServices) == 0 && !nextXl2tpd {
		return nil
	}
	// The renderer writes unit files into the agent-owned artifact
	// directory, which is not on systemd's default unit search path.
	// `systemctl link` admits exactly those absolute paths; every
	// path is produced by the renderer and validated by
	// validatePPPPlan, so nothing user-controlled reaches argv.
	for _, name := range nextServices {
		if err := c.run(ctx, "link", artifactUnitPath(name)); err != nil {
			return err
		}
	}
	if err := c.run(ctx, "daemon-reload"); err != nil {
		return err
	}
	for _, s := range nextServices {
		if err := c.run(ctx, "restart", s); err != nil {
			return err
		}
		if err := c.run(ctx, "enable", s); err != nil {
			return err
		}
	}
	if nextXl2tpd {
		// autodial=yes in every LAC definition re-dials all tunnels
		// when the shared daemon restarts.
		if err := c.run(ctx, "restart", "xl2tpd"); err != nil {
			return err
		}
	}
	return nil
}

// isActive reads the unit state through the seam or the production
// systemctl call.
func (c *SystemdPPPController) isActive(ctx context.Context, unit string) (string, error) {
	if c.UnitStatus != nil {
		return c.UnitStatus(unit)
	}
	t := c.Timeout
	if t <= 0 {
		t = 20 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, t)
	defer cancel()
	out, err := exec.CommandContext(ctx, "systemctl", "is-active", unit).Output()
	return strings.TrimSpace(string(out)), err
}

func (c *SystemdPPPController) Verify(ctx context.Context, next map[string]string) error {
	services, xl2tpd := pppServices(next)
	for _, s := range services {
		state, err := c.isActive(ctx, s)
		if err != nil || state != "active" {
			return fmt.Errorf("PPP service %s is %s", s, state)
		}
		// Readback: the dialer must have created its stable ppp
		// device. pppd renames the unit via `ifname`, so the device
		// proves the dialer actually came up, not just that systemd
		// thinks the unit is running. Bounded wait: L2TP tunnels
		// take seconds; a dialer that never produces its device
		// fails the apply and the transaction rolls back.
		device := pppDeviceOfUnit(s, next)
		if device != "" {
			if err := c.waitDevice(ctx, device); err != nil {
				return err
			}
		}
	}
	if xl2tpd {
		state, err := c.isActive(ctx, "xl2tpd")
		if err != nil || state != "active" {
			return fmt.Errorf("xl2tpd is %s", state)
		}
	}
	return nil
}

// artifactUnitPath maps a rendered unit basename to its absolute
// artifact path for systemctl link.
func artifactUnitPath(name string) string {
	return "/var/lib/duckos-agent/wan-ppp/" + name
}

// pppDeviceOfUnit derives the expected ppp device from the rendered
// peer file: the `ifname` line. The renderer pins the name, so the
// parse is deterministic; an unparseable peer disables the readback
// (the is-active check above still ran).
func pppDeviceOfUnit(service string, next map[string]string) string {
	if !strings.HasSuffix(service, ".service") {
		return ""
	}
	peer := strings.TrimSuffix(service, ".service") + ".peer"
	raw, ok := next[peer]
	if !ok {
		return ""
	}
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "ifname ") {
			return strings.TrimSpace(strings.TrimPrefix(line, "ifname "))
		}
	}
	return ""
}

// waitDevice polls the ppp device readback with a bounded deadline.
func (c *SystemdPPPController) waitDevice(ctx context.Context, device string) error {
	deadline := time.Now().Add(c.deviceWait())
	var lastErr error
	for {
		present := false
		if c.DevicePresent != nil {
			present = c.DevicePresent(device)
		} else {
			ctx2, cancel := context.WithTimeout(ctx, 5*time.Second)
			out, err := exec.CommandContext(ctx2, "ip", "link", "show", device).Output()
			cancel()
			present = err == nil && strings.Contains(string(out), device)
		}
		if present {
			return nil
		}
		lastErr = fmt.Errorf("ppp device %s did not appear", device)
		if time.Now().After(deadline) {
			return lastErr
		}
		select {
		case <-ctx.Done():
			return lastErr
		case <-time.After(time.Second):
		}
	}
}

func (c *SystemdPPPController) deviceWait() time.Duration {
	if c.Timeout <= 0 {
		return 20 * time.Second
	}
	if c.Timeout > 45*time.Second {
		return 45 * time.Second
	}
	return c.Timeout
}
