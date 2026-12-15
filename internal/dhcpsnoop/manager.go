// dhcpsnoop/manager.go: the snooping/DAI enforcement manager. Desired
// state is a 0600 journal; every apply runs the rendered atomic batch
// through the scoped nft launcher (check → apply with a precise
// capability error on refusal); bindings refresh from the dnsmasq
// lease file on every sync; reconcile-on-start re-applies the journal.
package dhcpsnoop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/privatefile"
)

// BatchApplier is the scoped enforcement transport (the nft launcher).
// Check runs nft --check (the capability preflight), Apply commits.
type BatchApplier interface {
	Check(batch []byte) error
	Apply(batch []byte) error
	// Ruleset returns the live ruleset (bounded) for readback; may be
	// empty when unavailable.
	Ruleset(ctx context.Context) (string, error)
}

// Manager owns the enforcement state.
type EnforcementManager struct {
	mu        sync.Mutex
	dir       string
	applier   BatchApplier
	leaseFile string
	// MgmtPorts returns the ports carrying management traffic; their
	// untrusted marking is refused (anti-lockout).
	MgmtPorts func() []string
	lastError string
	applied   bool
}

func journalPath(dir string) string { return filepath.Join(dir, "dhcp-snoop.json") }

// NewManager wires the manager over a private state directory.
func NewEnforcementManager(dir string, applier BatchApplier, leaseFile string) *EnforcementManager {
	return &EnforcementManager{dir: dir, applier: applier, leaseFile: leaseFile}
}

func (m *EnforcementManager) load() (EnforcementConfig, error) {
	raw, err := privatefile.Read(journalPath(m.dir), 64<<10)
	if os.IsNotExist(err) {
		return EnforcementConfig{SchemaVersion: 1}, nil
	}
	if err != nil {
		return EnforcementConfig{}, err
	}
	var cfg EnforcementConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return EnforcementConfig{}, fmt.Errorf("dhcpsnoop: journal corrupt: %w", err)
	}
	return cfg, nil
}

func (m *EnforcementManager) persist(cfg EnforcementConfig) error {
	data, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	return privatefile.Write(journalPath(m.dir), data, 64<<10)
}

// Desired returns the durable desired state.
func (m *EnforcementManager) Desired() (EnforcementConfig, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.load()
}

// Apply validates (including the management anti-lockout gate),
// renders the batch, runs the capability preflight (nft --check) and
// commits. The journal is updated only after the kernel accepted the
// batch.
func (m *EnforcementManager) Apply(ctx context.Context, cfg EnforcementConfig) error {
	if err := cfg.Canonical(); err != nil {
		return err
	}
	if m.MgmtPorts != nil {
		if err := cfg.ValidateRefusesMgmt(m.MgmtPorts()); err != nil {
			return err
		}
	}
	if m.applier == nil {
		return errors.New("dhcpsnoop: enforcement transport is unavailable; desired state kept, nothing applied")
	}
	leaseFile := cfg.LeaseFile
	if leaseFile == "" {
		m.mu.Lock()
		leaseFile = m.leaseFile
		m.mu.Unlock()
	}
	bindings := bindingsFromLeases(leaseFile)
	batch, err := RenderBatch(cfg, bindings)
	if err != nil {
		return err
	}
	// Capability preflight: an unsupported operation fails closed with
	// the precise nft error (missing kernel support, missing expressions).
	if err := m.applier.Check(batch); err != nil {
		return fmt.Errorf("dhcpsnoop: kernel capability preflight failed: %w", err)
	}
	if err := m.applier.Apply(batch); err != nil {
		return fmt.Errorf("dhcpsnoop: enforcement apply failed: %w", err)
	}
	m.mu.Lock()
	m.lastError = ""
	m.applied = cfg.Enabled
	m.mu.Unlock()
	return m.persist(cfg)
}

// SyncBindings refreshes the binding table from the lease file and
// re-applies the batch. Called on a tick and from the lease observer.
func (m *EnforcementManager) SyncBindings(ctx context.Context) error {
	m.mu.Lock()
	cfg, err := m.load()
	applier := m.applier
	m.mu.Unlock()
	if err != nil || !cfg.Enabled || applier == nil {
		return err
	}
	batch, err := RenderBatch(cfg, bindingsFromLeases(cfg.LeaseFile))
	if err != nil {
		return err
	}
	if err := applier.Check(batch); err != nil {
		return fmt.Errorf("dhcpsnoop: binding sync preflight failed: %w", err)
	}
	return applier.Apply(batch)
}

// ReconcileOnStart re-applies the journal; errors are recorded, never
// fatal (the launcher may not be up yet).
func (m *EnforcementManager) ReconcileOnStart() {
	if err := m.SyncBindings(context.Background()); err != nil {
		m.mu.Lock()
		m.lastError = err.Error()
		m.mu.Unlock()
	}
}

// Counters reads back the live enforcement state.
func (m *EnforcementManager) Counters(ctx context.Context) (Counters, error) {
	m.mu.Lock()
	cfg, err := m.load()
	applier := m.applier
	lastErr := m.lastError
	applied := m.applied
	m.mu.Unlock()
	out := Counters{Enabled: cfg.Enabled && applied, Bridge: cfg.Bridge}
	if err != nil {
		return out, nil
	}
	for _, p := range cfg.Ports {
		if !p.Trusted {
			out.Untrusted = append(out.Untrusted, p.Name)
		}
	}
	out.BindingCount = len(bindingsFromLeases(cfg.LeaseFile))
	out.Drops = map[string]uint64{}
	if applier != nil && out.Enabled {
		rs, err := applier.Ruleset(ctx)
		if err == nil {
			out.Ruleset = rs
			out.Drops = parseDropCounters(rs)
		} else if lastErr != "" {
			out.Drops["syncError"] = 1
		}
	}
	if lastErr != "" {
		out.Drops["lastError"] = 1
	}
	return out, nil
}

var counterLine = regexp.MustCompile(`counter packets (\d+)`)

// parseDropCounters extracts the per-chain drop counters from the
// ruleset text (bounded, best-effort).
func parseDropCounters(ruleset string) map[string]uint64 {
	out := map[string]uint64{}
	var chain string
	for _, line := range strings.Split(ruleset, "\n") {
		if strings.Contains(line, "chain ingress_") {
			chain = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(strings.SplitN(line, "chain ", 2)[1]), " {"))
			continue
		}
		if m := counterLine.FindStringSubmatch(line); m != nil && strings.Contains(line, "drop") && chain != "" {
			n, _ := strconv.ParseUint(m[1], 10, 64)
			out[chain] += n
		}
	}
	return out
}

// bindingsFromLeases reads the authoritative binding table from the
// dnsmasq lease file: only valid IPv4 leases with a parseable MAC.
func bindingsFromLeases(path string) []Binding {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	leases := ParseDnsmasqLeases(raw)
	out := make([]Binding, 0, len(leases))
	for _, l := range leases {
		ip, err := netip.ParseAddr(l.IP)
		if err != nil || !ip.Is4() {
			continue
		}
		if l.MAC == "" || l.MAC == "00:00:00:00:00:00" {
			continue
		}
		out = append(out, Binding{IP: ip, MAC: l.MAC})
	}
	return out
}

// DefaultLeaseWatchInterval is the production lease-file poll interval.
const DefaultLeaseWatchInterval = 30 * time.Second

// WatchLeaseFile re-syncs bindings when the lease file changes. Runs
// until stop is closed; the tick is coarse (the binding table is not
// latency-critical).
func (m *EnforcementManager) WatchLeaseFile(stop <-chan struct{}, tick time.Duration) {
	// A zero tick (the Agent host passes 0) means the caller did not
	// configure an interval: fall back to the production default instead
	// of panicking in time.NewTicker on a fresh install where the lease
	// file is not yet wired (full-qualification §3, VM B witness).
	if tick <= 0 {
		tick = DefaultLeaseWatchInterval
	}
	var last time.Time
	ticker := time.NewTicker(tick)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			if info, err := os.Stat(m.leaseFile); err == nil && !info.ModTime().Equal(last) {
				last = info.ModTime()
				_ = m.SyncBindings(context.Background())
			}
		}
	}
}
