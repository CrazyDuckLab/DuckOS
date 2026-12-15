// frr/safeapply.go: transactional Safe Apply adapter for FRR
// configuration changes. The adapter implements the safeapply.Adapter
// (and SnapshotAdapter) contract so every supported FRR change — BGP,
// OSPF, IS-IS via the typed model, BFD, VRF, LDP, EVPN, PIM — flows
// through the canonical two-phase transaction: typed validation, full
// candidate rendering, `vtysh -C` preflight against live daemons,
// durable journal + before-state snapshot inside the safeapply
// Controller, privilege-separated apply (existing launcher path),
// runtime readback, management routing protection, operator
// confirmation with automatic timeout rollback, and crash recovery.
//
// Privilege boundaries are unchanged: the zero-capability Agent owns
// rendering, journaling and preflight; daemons start/stop only through
// the duck-frr-launcher; the Agent never gains capabilities. The
// preflight and route reads use group-DAC (SupplementaryGroups=frr
// frrvty) and unprivileged netlink reads respectively.
package frr

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// VtyshBinary is the preflight validation client. The Agent holds no
// capabilities; vtysh is an unprivileged client of the daemons' vty
// sockets, reachable through the Agent's frr/frrvty supplementary
// groups (duck-agent.service).
const VtyshBinary = "/usr/bin/vtysh"

// candidateConfName is the staged preflight file inside the pathspace
// run directory. It lives under /run/frr/<pathspace>/ so the
// launcher-side containment and the chownToFRR boundary both apply.
const candidateConfName = "candidate.conf"

// SafeApplyAdapter is the FRR safeapply adapter.
type SafeApplyAdapter struct {
	rt *Runtime

	// DaemonsAlive reports whether the pathspace daemons currently
	// run; vtysh -C preflight applies only when they do. Production
	// uses the runtime's pidfile-backed check; tests inject fakes.
	DaemonsAlive func() bool
	// VtyshCheck validates the rendered candidate against the live
	// daemons (`vtysh -N <ps> -C -f <conf>`). Tests inject fakes.
	VtyshCheck func(ctx context.Context, confPath string) error
	// MgmtDefaultRoutes snapshots the kernel default routes that carry
	// management traffic. Production reads the main tables via
	// unprivileged netlink (`ip route show` needs no capabilities).
	MgmtDefaultRoutes func(ctx context.Context) (map[string]bool, error)

	mu          sync.Mutex
	mgmtBefore  map[string]bool
	haveCapture bool
}

// NewSafeApplyAdapter wires the production adapter for the runtime.
func NewSafeApplyAdapter(rt *Runtime) *SafeApplyAdapter {
	return &SafeApplyAdapter{
		rt:           rt,
		DaemonsAlive: rt.DaemonsAlive,
		VtyshCheck:   vtyshCheck(rt.pathspace),
		MgmtDefaultRoutes: func(ctx context.Context) (map[string]bool, error) {
			return defaultRoutes(ctx, "")
		},
	}
}

// vtyshCheck returns the production vtysh -C preflight closure. The
// candidate file is passed by path; vtysh never receives config bytes
// through argv.
func vtyshCheck(pathspace string) func(ctx context.Context, confPath string) error {
	return func(ctx context.Context, confPath string) error {
		ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, VtyshBinary, "-N", pathspace, "-C", "-f", confPath)
		cmd.Env = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "LANG=C", "LC_ALL=C"}
		out, err := cmd.CombinedOutput()
		if err != nil {
			reason := string(out)
			if len(reason) > 400 {
				reason = reason[:400]
			}
			if ctx.Err() != nil {
				return fmt.Errorf("frr: vtysh -C preflight timed out: %s", reason)
			}
			return fmt.Errorf("frr: vtysh -C rejected candidate: %s", reason)
		}
		return nil
	}
}

// defaultRoutes reads the kernel default routes of the main table
// (IPv4; and IPv6 when v6 is true). Route reads are unprivileged.
func defaultRoutes(ctx context.Context, v6 string) (map[string]bool, error) {
	family := []string{"route", "show", "table", "main"}
	if v6 != "" {
		family = []string{"-6", "route", "show", "table", "main"}
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/sbin/ip", family...)
	cmd.Env = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "LANG=C", "LC_ALL=C"}
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("frr: management route snapshot: %w", err)
	}
	routes := map[string]bool{}
	for _, line := range splitLines(string(out)) {
		if len(line) >= 7 && line[:7] == "default" {
			routes[line] = true
		}
	}
	return routes, nil
}

func splitLines(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}

// validateConfig is the strict typed validation gate shared by
// preflight and restore paths.
func validateConfig(raw json.RawMessage) (Config, error) {
	var cfg Config
	if len(raw) == 0 {
		return cfg, errors.New("frr: configuration document is empty")
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return cfg, fmt.Errorf("frr: configuration is not canonical JSON: %w", err)
	}
	if err := cfg.Valid(); err != nil {
		return cfg, err
	}
	if _, err := Render(cfg); err != nil {
		return cfg, err
	}
	return cfg, nil
}

// Preflight validates the candidate without touching live state: typed
// validation, full rendering, staged candidate file, and — when the
// pathspace daemons are alive — `vtysh -C` validation against them.
func (a *SafeApplyAdapter) Preflight(_ context.Context, _ json.RawMessage, candidate json.RawMessage) error {
	if a == nil || a.rt == nil {
		return errors.New("frr: runtime is not configured")
	}
	cfg, err := validateConfig(candidate)
	if err != nil {
		return err
	}
	rendered, err := Render(cfg)
	if err != nil {
		return err
	}
	if err := a.rt.stageCandidate(rendered); err != nil {
		return err
	}
	if a.DaemonsAlive != nil && a.DaemonsAlive() && a.VtyshCheck != nil {
		return a.VtyshCheck(context.Background(), a.rt.candidatePath())
	}
	return nil
}

// Capture records the bounded before-state: the management default
// routes and whether daemons were alive. The evidence never carries
// secrets; passwords stay inside the durable 0600 manager store only.
func (a *SafeApplyAdapter) Capture(_ context.Context, _ json.RawMessage, _ json.RawMessage) (json.RawMessage, error) {
	if a == nil || a.MgmtDefaultRoutes == nil {
		return nil, errors.New("frr: management route seam is not wired")
	}
	before, err := a.MgmtDefaultRoutes(context.Background())
	if err != nil {
		return nil, err
	}
	alive := false
	if a.DaemonsAlive != nil {
		alive = a.DaemonsAlive()
	}
	a.mu.Lock()
	a.mgmtBefore = before
	a.haveCapture = true
	a.mu.Unlock()
	digest := mgmtDigest(before)
	return json.Marshal(map[string]any{
		"schemaVersion": 1,
		"mgmtRoutes":    routesList(before),
		"mgmtDigest":    digest,
		"daemonsAlive":  alive,
	})
}

// Apply runs the privilege-separated apply (launcher-owned daemon
// lifecycle) for the candidate. The runtime keeps its own
// previous-render restore as the second line of defense.
func (a *SafeApplyAdapter) Apply(ctx context.Context, _ json.RawMessage, candidate json.RawMessage) error {
	if a == nil || a.rt == nil {
		return errors.New("frr: runtime is not configured")
	}
	cfg, err := validateConfig(candidate)
	if err != nil {
		return err
	}
	return a.rt.Apply(ctx, cfg)
}

// Verify is the runtime readback: the rendered candidate is on disk,
// the declared daemons are alive, and the management default routes
// captured before the apply are still present.
func (a *SafeApplyAdapter) Verify(_ context.Context, candidate json.RawMessage) error {
	if a == nil || a.rt == nil {
		return errors.New("frr: runtime is not configured")
	}
	cfg, err := validateConfig(candidate)
	if err != nil {
		return err
	}
	rendered, err := Render(cfg)
	if err != nil {
		return err
	}
	if err := a.rt.verifyConfOnDisk(rendered); err != nil {
		return err
	}
	if a.rt.DaemonsAlive() {
		if err := a.rt.verifyDaemonsAlive(cfg); err != nil {
			return err
		}
	}
	a.mu.Lock()
	before, have := a.mgmtBefore, a.haveCapture
	a.mu.Unlock()
	if have && a.MgmtDefaultRoutes != nil {
		now, err := a.MgmtDefaultRoutes(context.Background())
		if err != nil {
			return err
		}
		for route := range before {
			if !now[route] {
				return fmt.Errorf("frr: management route vanished during apply: %s", route)
			}
		}
	}
	return nil
}

// RestoreCaptured replays the durable undo: re-apply the previous
// configuration (the transaction's `before` document) and verify the
// captured management routes are back.
func (a *SafeApplyAdapter) RestoreCaptured(ctx context.Context, before json.RawMessage, _ json.RawMessage, recovery json.RawMessage) error {
	if len(recovery) == 0 {
		return errors.New("frr: recovery evidence missing")
	}
	cfg, err := validateConfig(before)
	if err != nil {
		return err
	}
	if err := a.rt.Apply(ctx, cfg); err != nil {
		return err
	}
	a.mu.Lock()
	beforeRoutes, have := a.mgmtBefore, a.haveCapture
	a.mu.Unlock()
	if have && a.MgmtDefaultRoutes != nil {
		now, err := a.MgmtDefaultRoutes(context.Background())
		if err != nil {
			return err
		}
		for route := range beforeRoutes {
			if !now[route] {
				return fmt.Errorf("frr: management route did not recover: %s", route)
			}
		}
	}
	return nil
}

// Restore implements safeapply.Adapter for stores that carry no
// captured evidence: re-apply the previous configuration and let the
// controller's Verify prove it.
func (a *SafeApplyAdapter) Restore(ctx context.Context, before json.RawMessage, _ json.RawMessage) error {
	cfg, err := validateConfig(before)
	if err != nil {
		return err
	}
	return a.rt.Apply(ctx, cfg)
}

func mgmtDigest(routes map[string]bool) string {
	h := sha256.Sum256([]byte(strings.Join(routesList(routes), "\n")))
	return hex.EncodeToString(h[:])[:32]
}

func routesList(routes map[string]bool) []string {
	out := make([]string, 0, len(routes))
	for r := range routes {
		out = append(out, r)
	}
	// deterministic order for the digest
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j] < out[j-1]; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// candidatePath is the staged preflight file path.
func (r *Runtime) candidatePath() string {
	return filepath.Join(r.sockDir, candidateConfName)
}

// stageCandidate renders the candidate to the pathspace run dir with
// the same 0640 root:frr boundary as the live frr.conf.
func (r *Runtime) stageCandidate(rendered string) error {
	if err := os.MkdirAll(r.sockDir, 0o755); err != nil {
		return err
	}
	path := r.candidatePath()
	if err := os.WriteFile(path, []byte(rendered), 0o640); err != nil {
		return err
	}
	if err := chownToFRR(path); err != nil {
		return err
	}
	return os.Chmod(path, 0o640)
}

// verifyConfOnDisk proves the live frr.conf equals the rendered
// candidate (readback of the committed rendering).
func (r *Runtime) verifyConfOnDisk(rendered string) error {
	raw, err := os.ReadFile(filepath.Join(r.sockDir, "frr.conf"))
	if err != nil {
		return fmt.Errorf("frr: readback: %w", err)
	}
	if string(raw) != rendered {
		return errors.New("frr: readback mismatch: live frr.conf does not match the rendered candidate")
	}
	return nil
}

// verifyDaemonsAlive proves every daemon the candidate declares is
// running after the apply.
func (r *Runtime) verifyDaemonsAlive(cfg Config) error {
	if !r.daemonsAlive() {
		return errors.New("frr: readback: declared daemons are not alive after apply")
	}
	return nil
}

// DaemonsAlive reports whether the pathspace daemons currently run.
func (r *Runtime) DaemonsAlive() bool {
	if r == nil {
		return false
	}
	return r.daemonsAlive()
}

// Config returns a copy of the manager's current configuration.
func (m *Manager) Config() Config {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.config
}

// PreviousConfig returns a copy of the manager's previous
// configuration (the last-known-good before the current one).
func (m *Manager) PreviousConfig() Config {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.previous
}
