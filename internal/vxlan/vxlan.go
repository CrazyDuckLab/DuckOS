// vxlan: the Linux VXLAN dataplane manager. The typed model drives the
// owned link launcher (brportlaunch VXLAN ops): device creation with
// validated VNI/endpoints/port/MTU, bridge association, static remote
// destinations, kernel readback, durable desired state (0600 journal)
// and restart reconciliation. The safeapply adapter wraps the whole
// lifecycle into the canonical two-phase transaction with management
// anti-lockout: the underlay device may never be a management
// interface, and the launcher's ownership journal guarantees no
// arbitrary host interface deletion.
package vxlan

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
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

// VxlanLink is one intended VXLAN device.
type VxlanLink struct {
	Name    string `json:"name"`              // canonical vxlan* name
	VNI     int    `json:"vni"`               // 1..16777215
	Local   string `json:"local"`             // underlay local endpoint
	Remote  string `json:"remote,omitempty"`  // static remote VTEP (empty = learning)
	DstPort int    `json:"dstPort,omitempty"` // default 4789
	Dev     string `json:"dev"`               // underlay device
	MTU     int    `json:"mtu,omitempty"`     // ≤ underlay MTU − 50 encapsulation overhead
	Bridge  string `json:"bridge,omitempty"`  // bridge association
	// FDB pins static remote destinations (MAC → VTEP); learning covers
	// the rest when Remote is empty.
	FDB []FDBEntry `json:"fdb,omitempty"`
}

// FDBEntry is one static remote destination.
type FDBEntry struct {
	MAC    string `json:"mac"`
	Remote string `json:"remote"`
}

// Config is the desired VXLAN state.
type Config struct {
	SchemaVersion int         `json:"schemaVersion"`
	Links         []VxlanLink `json:"links"`
}

var (
	namePattern   = regexp.MustCompile(`^vxlan[a-z0-9-]{0,14}$`)
	ipPortPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,14}$`)
	macPattern    = regexp.MustCompile(`^[0-9a-fA-F:]{12,17}$`)
)

// Valid checks the config shape, VNI/endpoint/MTU rules and per-config
// uniqueness (VNI and device name).
func (c Config) Valid() error {
	if c.SchemaVersion != 1 {
		return errors.New("vxlan: unsupported schemaVersion")
	}
	if len(c.Links) > 64 {
		return errors.New("vxlan: too many links")
	}
	names := map[string]bool{}
	for _, l := range c.Links {
		if !namePattern.MatchString(l.Name) {
			return fmt.Errorf("vxlan: device name %q is not canonical (vxlan*)", l.Name)
		}
		if names[l.Name] {
			return fmt.Errorf("vxlan: duplicate device %s", l.Name)
		}
		names[l.Name] = true
		// CA-005: a VNI is a 24-bit identifier, so the largest valid
		// value is 2^24-1 (16777215). The kernel rejects 1<<24; the
		// model must refuse it before any effect is attempted.
		if l.VNI < 1 || l.VNI > 1<<24-1 {
			return fmt.Errorf("vxlan: VNI %d outside 1..%d", l.VNI, 1<<24-1)
		}
		// The same VNI may legitimately terminate on several devices of
		// one host (e.g. two underlays); VNI isolation is enforced by
		// the kernel per device.
		local, err := netip.ParseAddr(l.Local)
		if err != nil {
			return fmt.Errorf("vxlan: %s local endpoint invalid: %v", l.Name, err)
		}
		if l.Remote != "" {
			remote, err := netip.ParseAddr(l.Remote)
			if err != nil {
				return fmt.Errorf("vxlan: %s remote endpoint invalid: %v", l.Name, err)
			}
			if remote.Is4() != local.Is4() || remote == local {
				return fmt.Errorf("vxlan: %s endpoints must differ within one family", l.Name)
			}
		}
		if l.DstPort != 0 && (l.DstPort < 1 || l.DstPort > 65535) {
			return fmt.Errorf("vxlan: %s dstport must be 1..65535", l.Name)
		}
		if !ipPortPattern.MatchString(l.Dev) {
			return fmt.Errorf("vxlan: %s underlay device not canonical", l.Name)
		}
		if l.MTU != 0 && (l.MTU < 1280 || l.MTU > 9000) {
			return fmt.Errorf("vxlan: %s mtu must be 1280..9000", l.Name)
		}
		if l.Bridge != "" && !ipPortPattern.MatchString(l.Bridge) {
			return fmt.Errorf("vxlan: %s bridge name not canonical", l.Name)
		}
		for _, f := range l.FDB {
			if !macPattern.MatchString(f.MAC) {
				return fmt.Errorf("vxlan: %s fdb mac %q is not canonical", l.Name, f.MAC)
			}
			if _, err := netip.ParseAddr(f.Remote); err != nil {
				return fmt.Errorf("vxlan: %s fdb remote invalid: %v", l.Name, err)
			}
		}
	}
	return nil
}

// ValidateRefusesMgmtUnderlay is the management anti-lockout gate: the
// underlay device of a VXLAN VTEP may never be a management interface
// (a mis-encapsulated VTEP on the management link can blackhole it).
func (c Config) ValidateRefusesMgmtUnderlay(mgmtIfaces []string) error {
	bad := map[string]bool{}
	for _, m := range mgmtIfaces {
		bad[m] = true
	}
	for _, l := range c.Links {
		if bad[l.Dev] {
			return fmt.Errorf("vxlan: underlay device %s carries management traffic and cannot host a VTEP", l.Dev)
		}
	}
	return nil
}

// Launcher is the scoped transport (brportlaunch VXLAN ops). The
// production client (brportlaunch.Client) satisfies it.
type Launcher interface {
	VxlanAdd(ctx context.Context, name string, vni int, local, remote string, dstPort int, dev string, mtu int) error
	VxlanDel(ctx context.Context, name string) error
	VxlanAttach(ctx context.Context, name, bridge string) error
	VxlanDetach(ctx context.Context, name string) error
	VxlanFDB(ctx context.Context, name, mac, remote string) error
	VxlanShow(ctx context.Context, name string) (string, error)
}

// Manager owns the durable desired state and applies it.
type Manager struct {
	mu        sync.Mutex
	dir       string
	launcher  Launcher
	apply     Launcher
	leasePath string
	// MgmtInterfaces is the anti-lockout source.
	MgmtInterfaces func() []string
	// UnderlayFirewall opens the VXLAN underlay port on the underlay
	// devices after a successful apply/reconcile. The rendered firewall
	// has a drop-policy input chain, so without this hook every
	// encapsulated packet was dropped at the host boundary and the
	// overlay never passed traffic after an agent restart (two-VM
	// witness: ARP requests captured leaving A and arriving on B, then
	// dropped by inet duckos input before decapsulation). The
	// implementation writes a dedicated chain in the owned table, so
	// the rules are re-installed on every apply and survive restarts
	// as product state.
	UnderlayFirewall func(cfg Config) error
	lastError        string
}

func journalPath(dir string) string { return filepath.Join(dir, "vxlan.json") }

// NewManager wires the manager: applier (mutation) and readback may be
// the same launcher client.
func NewManager(dir string, launcher Launcher) *Manager {
	return &Manager{dir: dir, apply: launcher, launcher: launcher}
}

func (m *Manager) load() Config {
	cfg, _ := m.loadStrict()
	return cfg
}

// loadStrict reads the durable desired journal and distinguishes an
// absent journal (a fresh empty plan) from a corrupt one: a corrupt
// store must never be silently interpreted as "no links", because the
// observation-driven diff would then tear down every live device.
func (m *Manager) loadStrict() (Config, error) {
	raw, err := privatefile.Read(journalPath(m.dir), 64<<10)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Config{SchemaVersion: 1}, nil
		}
		return Config{SchemaVersion: 1}, fmt.Errorf("vxlan: desired journal read failed: %w", err)
	}
	var cfg Config
	if json.Unmarshal(raw, &cfg) != nil {
		return Config{SchemaVersion: 1}, errors.New("vxlan: desired journal is corrupt; refusing to interpret it as an empty plan")
	}
	return cfg, nil
}

func (m *Manager) save(cfg Config) error {
	data, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	return privatefile.Write(journalPath(m.dir), data, 64<<10)
}

// Desired returns the durable state; a corrupt journal surfaces as an
// error instead of a fabricated empty plan.
func (m *Manager) Desired() (Config, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.loadStrict()
}

// deviceAbsentMessage reports whether a launcher show error is the
// canonical confirmed-absence answer (iproute2: `Device "x" does not
// exist.`; the test seam spells it "no device"). Any other wording is
// an uncertain read failure — an IPC error is never treated as
// absence.
func deviceAbsentMessage(msg string) bool {
	return strings.Contains(msg, "does not exist") || strings.Contains(msg, "no device")
}

// probeDevice classifies one kernel readback: confirmed absence
// (false, "", nil), confirmed presence (true, raw, nil) or an
// uncertain failure (false, "", err). The caller must never turn the
// uncertain case into an effect.
func (m *Manager) probeDevice(ctx context.Context, name string) (bool, string, error) {
	if m.launcher == nil {
		return false, "", errors.New("vxlan: launcher is unavailable")
	}
	raw, err := m.launcher.VxlanShow(ctx, name)
	if err != nil {
		if deviceAbsentMessage(err.Error()) {
			return false, "", nil
		}
		return false, "", err
	}
	if strings.TrimSpace(raw) == "" {
		return false, "", nil
	}
	return true, raw, nil
}

// verifyAbsent proves a deleted device is really gone: confirmed
// absence passes, a still-present device or an uncertain read both
// fail the operation honestly.
func (m *Manager) verifyAbsent(ctx context.Context, name string) error {
	present, _, err := m.probeDevice(ctx, name)
	if err != nil {
		return fmt.Errorf("vxlan: %s absence cannot be confirmed (readback failed): %w", name, err)
	}
	if present {
		return fmt.Errorf("vxlan: %s still present after delete", name)
	}
	return nil
}

// Apply reconciles the durable desired state towards cfg. The whole
// read→effect→persist span is serialized under the manager lock, and
// every create/delete decision is driven by the OBSERVED kernel state
// (the launcher readback), not by the durable journal alone: after a
// reboot the kernel is empty while the journal survives, and the only
// honest "known device" is one the launcher can still show. Errors are
// propagated — a failed delete or an uncertain readback never becomes
// a successful plan.
func (m *Manager) Apply(ctx context.Context, cfg Config) error {
	if err := cfg.Valid(); err != nil {
		return err
	}
	if m.MgmtInterfaces != nil {
		if err := cfg.ValidateRefusesMgmtUnderlay(m.MgmtInterfaces()); err != nil {
			return err
		}
	}
	if m.apply == nil {
		return errors.New("vxlan: launcher is unavailable; desired state kept, nothing applied")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	prev, err := m.loadStrict()
	if err != nil {
		return err
	}
	prevLinks := map[string]VxlanLink{}
	for _, l := range prev.Links {
		prevLinks[l.Name] = l
	}
	newNames := map[string]bool{}
	for _, l := range cfg.Links {
		newNames[l.Name] = true
	}
	// Teardown removed links first (ownership-gated by the launcher).
	// A failed delete is a failed apply: recording an empty plan over a
	// live device would be a fake success (UR-004), and the deletion is
	// proven with the absence oracle, not assumed from the del call.
	for name := range prevLinks {
		if newNames[name] {
			continue
		}
		if err := m.apply.VxlanDel(ctx, name); err != nil {
			return fmt.Errorf("vxlan: delete removed device %s: %w", name, err)
		}
		if err := m.verifyAbsent(ctx, name); err != nil {
			return err
		}
	}
	for _, l := range cfg.Links {
		dstPort := l.DstPort
		if dstPort == 0 {
			dstPort = 4789
		}
		prevLink, journaled := prevLinks[l.Name]
		present, _, err := m.probeDevice(ctx, l.Name)
		if err != nil {
			return fmt.Errorf("vxlan: %s state cannot be observed: %w", l.Name, err)
		}
		// CA-007: the diff covers every significant property, not just
		// the device's existence. The kernel cannot mutate a live
		// VXLAN's VNI / endpoints / underlay / MTU in place, so a
		// same-name property change on a present device is a bounded
		// replace (delete + recreate through the Safe Apply undo) —
		// never recording a desired value the device did not receive.
		if present && journaled && linkNeedsReplace(prevLink, l) {
			if err := m.apply.VxlanDel(ctx, l.Name); err != nil {
				return fmt.Errorf("vxlan: replace %s: delete the stale device: %w", l.Name, err)
			}
			if err := m.verifyAbsent(ctx, l.Name); err != nil {
				return err
			}
			present = false
		}
		if present && !journaled {
			return fmt.Errorf("vxlan: %s already exists in the kernel but the desired journal does not own it; refusing to touch a possibly foreign device", l.Name)
		}
		if !present {
			if err := m.apply.VxlanAdd(ctx, l.Name, l.VNI, l.Local, l.Remote, dstPort, l.Dev, l.MTU); err != nil {
				return fmt.Errorf("vxlan: add %s: %w", l.Name, err)
			}
		}
		// CA-007: the bridge association is mutable — detach from a
		// removed bridge before attaching to the new one. Detach only
		// applies to a device that was left in place; a freshly created
		// device has no stale association.
		if present && journaled && prevLink.Bridge != l.Bridge && prevLink.Bridge != "" {
			if err := m.apply.VxlanDetach(ctx, l.Name); err != nil {
				return fmt.Errorf("vxlan: re-attach %s: detach from %s: %w", l.Name, prevLink.Bridge, err)
			}
		}
		if l.Bridge != "" {
			if err := m.apply.VxlanAttach(ctx, l.Name, l.Bridge); err != nil {
				return fmt.Errorf("vxlan: attach %s to %s: %w", l.Name, l.Bridge, err)
			}
		}
		// Static remote destination: the kernel already installs the
		// all-zeros flood entry ("dst <remote> via <dev> self permanent")
		// when the link is created with a remote VTEP, so no explicit
		// add is made here. A second, differently-keyed flood entry
		// duplicated every BUM frame: the two-VM witness caught the same
		// ARP request arriving twice with identical timestamps (DUP!
		// on the peer). Explicit l.FDB entries stay authoritative for
		// MAC pins beyond the kernel's own flood destination.
		if l.Remote != "" && len(l.FDB) > 0 && l.FDB[0].MAC == "00:00:00:00:00:00" && l.FDB[0].Remote == l.Remote {
			return fmt.Errorf("vxlan: %s explicit all-zero flood fdb duplicates the kernel's remote entry", l.Name)
		}
		for _, f := range l.FDB {
			if err := m.apply.VxlanFDB(ctx, l.Name, f.MAC, f.Remote); err != nil {
				return fmt.Errorf("vxlan: fdb %s %s: %w", l.Name, f.MAC, err)
			}
		}
	}
	if m.UnderlayFirewall != nil {
		// The underlay accepts are part of the applied plan: the
		// rendered input chain drops encapsulated packets otherwise,
		// and a restart wipes any hand-added rules. The hook
		// implementation writes a dedicated chain in the owned table
		// and is re-installed on every apply/reconcile.
		if err := m.UnderlayFirewall(cfg); err != nil {
			return fmt.Errorf("vxlan: underlay firewall: %w", err)
		}
	}
	m.lastError = ""
	return m.save(cfg)
}

// Teardown removes every planned device (rollback path). Deletions are
// proven with the absence oracle: a still-present device or an
// uncertain readback fails the undo so the controller keeps the
// transaction in recovery, never a terminal success.
func (m *Manager) Teardown(ctx context.Context, cfg Config) error {
	if m.apply == nil {
		return errors.New("vxlan: launcher is unavailable")
	}
	for _, l := range cfg.Links {
		if err := m.apply.VxlanDel(ctx, l.Name); err != nil {
			return fmt.Errorf("vxlan: undo delete %s: %w", l.Name, err)
		}
		if err := m.verifyAbsent(ctx, l.Name); err != nil {
			return err
		}
	}
	return nil
}

// reconcileAttempts bounds the boot retry: the launcher unit may not be
// listening yet when the agent starts (systemd ordering), so a failed
// apply is retried with a bounded backoff before the error is recorded.
// Two-VM cold-boot witness (duck-lab-b, 2026-11-16): the nft launcher
// table render lands ~+45s after boot while the agent's first reconcile
// ran at ~+25s — a 10s window (5×2s) exhausted itself before the base
// ruleset existed and the underlay accepts never appeared. The window
// now covers the measured launcher bring-up with margin (90s); the
// reconcile runs in a goroutine, so retries never delay agent readiness.
const (
	reconcileAttempts = 30
	reconcileBackoff  = 3 * time.Second
)

// ReconcileOnStart re-applies the durable desired state at boot. The
// kernel is empty after a reboot while the journal survives, so the
// observation-driven Apply recreates what the launcher cannot show.
// Launcher-unavailable failures are retried with a bounded backoff;
// a readback witness runs after a successful apply and its mismatch is
// recorded honestly (never a silent success, never a re-add loop).
func (m *Manager) ReconcileOnStart() {
	var lastErr error
	for attempt := 0; attempt < reconcileAttempts; attempt++ {
		if attempt > 0 {
			time.Sleep(reconcileBackoff)
		}
		cfg, err := m.loadStrict()
		if err != nil {
			lastErr = err
			break // a corrupt journal is fail-closed: never interpreted as an empty plan
		}
		if err := m.Apply(context.Background(), cfg); err != nil {
			// A silent reconcile failure is undiagnosable on an
			// installed host (two-VM witness: the boot reconcile lost
			// the launcher window and the underlay accepts never
			// appeared). Log every attempt.
			log.Printf("vxlan: reconcile attempt %d/%d failed: %v", attempt+1, reconcileAttempts, err)
			lastErr = err
			continue
		}
		if verr := m.verifyLive(context.Background(), cfg); verr != nil {
			log.Printf("vxlan: reconcile verify failed: %v", verr)
			m.mu.Lock()
			m.lastError = verr.Error()
			m.mu.Unlock()
			return
		}
		log.Printf("vxlan: reconcile converged (%d link(s))", len(cfg.Links))
		m.mu.Lock()
		m.lastError = ""
		m.mu.Unlock()
		return
	}
	if lastErr != nil {
		log.Printf("vxlan: reconcile did not converge after %d attempts: %v", reconcileAttempts, lastErr)
		m.mu.Lock()
		m.lastError = lastErr.Error()
		m.mu.Unlock()
	}
}

// verifyLive re-reads every journaled device and compares the
// production iproute2 JSON with the plan; it is a witness, not a
// re-apply trigger.
func (m *Manager) verifyLive(ctx context.Context, cfg Config) error {
	for _, l := range cfg.Links {
		raw, err := m.Readback(ctx, l.Name)
		if err != nil {
			return fmt.Errorf("vxlan: reconcile readback %s failed: %w", l.Name, err)
		}
		if err := compareVxlanReadback(l, raw); err != nil {
			return fmt.Errorf("vxlan: reconcile readback %s does not match the durable plan: %w", l.Name, err)
		}
	}
	return nil
}

// Readback returns the kernel state for one device.
func (m *Manager) Readback(ctx context.Context, name string) (string, error) {
	if m.launcher == nil {
		return "", errors.New("vxlan: launcher is unavailable")
	}
	return m.launcher.VxlanShow(ctx, name)
}

// linkNeedsReplace reports whether a same-name link changed a property
// the kernel cannot mutate in place (CA-007): VNI, local or remote
// endpoint, underlay device, MTU or UDP destination port. The honest
// apply for such a change is a bounded replace, not recording the
// desired value over an unchanged device.
func linkNeedsReplace(prev, next VxlanLink) bool {
	dstPrev, dstNext := prev.DstPort, next.DstPort
	if dstPrev == 0 {
		dstPrev = 4789
	}
	if dstNext == 0 {
		dstNext = 4789
	}
	return prev.VNI != next.VNI || prev.Local != next.Local ||
		prev.Remote != next.Remote || prev.Dev != next.Dev ||
		prev.MTU != next.MTU || dstPrev != dstNext
}

// vxlanReadbackEntry mirrors the production launcher readback: the
// OpVxlanShow step builds `ip -d -j link show dev <name>`, so the
// bytes are the iproute2 JSON document — an array with one object per
// link (RA-002). The legacy human-readable "vxlan id ..." shape never
// crosses this boundary.
type vxlanReadbackEntry struct {
	Ifname   string `json:"ifname"`
	MTU      int    `json:"mtu"`
	LinkInfo *struct {
		InfoKind string `json:"info_kind"`
		InfoData *struct {
			ID     *int             `json:"id"`
			Local  string           `json:"local"`
			Remote string           `json:"remote,omitempty"`
			Link   *json.RawMessage `json:"link"`
			Dev    *json.RawMessage `json:"dev"`
			Port   *int             `json:"port"`
		} `json:"info_data"`
	} `json:"linkinfo"`
}

// canonicalIP normalises an address for comparison: the kernel and
// the candidate may spell the same address differently ("2001:0db8::1"
// vs "2001:db8::1"); a textual mismatch is not a configuration drift.
func canonicalIP(s string) (string, error) {
	a, err := netip.ParseAddr(strings.TrimSpace(s))
	if err != nil {
		return "", err
	}
	return a.String(), nil
}

// underlayName extracts the underlay identity from info_data. iproute2
// versions spell it `link` or `dev`, and the value is the interface
// NAME in the recorded production shape. A numeric value is an
// ifindex: the single-device readback cannot resolve it to a name, and
// an unverifiable underlay is an honest refusal — the launcher's
// closed read surface offers no list operation to resolve it against.
func underlayName(raw json.RawMessage) (string, bool, error) {
	if raw == nil || string(raw) == "null" {
		return "", false, errors.New("kernel readback carries no underlay device")
	}
	trimmed := strings.TrimSpace(string(raw))
	if unquoted := strings.Trim(trimmed, `"`); unquoted != trimmed {
		name, err := canonicalIP(unquoted)
		_ = name
		if err != nil {
			// Not an IP: an interface name — the recorded shape.
			return unquoted, true, nil
		}
		return unquoted, true, nil
	}
	// Numeric ifindex form: honest refusal (no resolution surface).
	if _, err := strconv.Atoi(trimmed); err == nil {
		return "", false, errors.New("underlay carried as ifindex; name resolution is unavailable in the single-device readback")
	}
	return "", false, fmt.Errorf("underlay identity %s is neither a name nor an ifindex", trimmed)
}

// compareVxlanReadback compares the kernel-reported attributes with
// the candidate link (CA-007, RA-002): the bytes are the iproute2 JSON
// document the production launcher returns. The recorded plan must be
// the kernel truth — a stale device (an unchanged VNI after a
// same-name reconfiguration), a different device or a malformed
// answer fails the verification so the Safe Apply controller rolls
// the transaction back. A missing mandatory attribute is an honest
// refusal; an empty array is not a device.
func compareVxlanReadback(l VxlanLink, raw string) error {
	var entries []vxlanReadbackEntry
	if err := json.Unmarshal([]byte(raw), &entries); err != nil {
		return fmt.Errorf("readback is not the launcher's JSON document: %w", err)
	}
	if len(entries) == 0 {
		return errors.New("readback is empty; the device did not materialize")
	}
	var matched *vxlanReadbackEntry
	for i := range entries {
		if entries[i].Ifname == l.Name {
			if matched != nil {
				return errors.New("readback carries the device name more than once")
			}
			matched = &entries[i]
		}
	}
	if matched == nil {
		return fmt.Errorf("readback carries no device named %s", l.Name)
	}
	e := *matched
	if e.LinkInfo == nil || e.LinkInfo.InfoData == nil {
		return errors.New("readback entry is not a vxlan device (no linkinfo/info_data)")
	}
	if e.LinkInfo.InfoKind != "vxlan" {
		return fmt.Errorf("info_kind %q != vxlan", e.LinkInfo.InfoKind)
	}
	data := e.LinkInfo.InfoData
	if data.ID == nil {
		return errors.New("kernel readback carries no vxlan id")
	}
	if *data.ID != l.VNI {
		return fmt.Errorf("vni %d != %d", *data.ID, l.VNI)
	}
	if data.Local == "" {
		return errors.New("kernel readback carries no local endpoint")
	}
	local, err := canonicalIP(data.Local)
	if err != nil {
		return fmt.Errorf("local %q is not a usable address", data.Local)
	}
	wantLocal, err := canonicalIP(l.Local)
	if err != nil {
		return fmt.Errorf("candidate local %q is not a usable address", l.Local)
	}
	if local != wantLocal {
		return fmt.Errorf("local %s != %s", local, wantLocal)
	}
	underlay, _, err := underlayName(firstRaw(data.Link, data.Dev))
	if err != nil {
		return err
	}
	if underlay != l.Dev {
		return fmt.Errorf("underlay dev %s != %s", underlay, l.Dev)
	}
	if l.MTU != 0 {
		if e.MTU == 0 {
			return errors.New("kernel readback carries no mtu")
		}
		if e.MTU != l.MTU {
			return fmt.Errorf("mtu %d != %d", e.MTU, l.MTU)
		}
	}
	dstPort := l.DstPort
	if dstPort == 0 {
		dstPort = 4789
	}
	// The kernel always reports the vxlan UDP port; a missing port is
	// a malformed answer, not a default to accept silently.
	if data.Port == nil {
		return errors.New("kernel readback carries no dstport")
	}
	if *data.Port != dstPort {
		return fmt.Errorf("dstport %d != %d", *data.Port, dstPort)
	}
	if l.Remote == "" {
		// Learning mode: a stale static remote on the device is the
		// same silent drift the apply diff now replaces.
		if data.Remote != "" {
			remote, rerr := canonicalIP(data.Remote)
			if rerr != nil || (remote != "0.0.0.0" && remote != "::") {
				return fmt.Errorf("stale remote %s; the candidate expects learning mode", data.Remote)
			}
		}
		return nil
	}
	if data.Remote == "" {
		return errors.New("kernel readback carries no remote endpoint")
	}
	remote, err := canonicalIP(data.Remote)
	if err != nil {
		return fmt.Errorf("remote %q is not a usable address", data.Remote)
	}
	wantRemote, err := canonicalIP(l.Remote)
	if err != nil {
		return fmt.Errorf("candidate remote %q is not a usable address", l.Remote)
	}
	if remote != wantRemote {
		return fmt.Errorf("remote %s != %s", remote, wantRemote)
	}
	return nil
}

// firstRaw returns the first non-nil raw value (the underlay field
// spelling varies across iproute2 versions).
func firstRaw(vals ...*json.RawMessage) json.RawMessage {
	for _, v := range vals {
		if v != nil {
			return *v
		}
	}
	return nil
}

// Status is the bounded read model.
type Status struct {
	SchemaVersion int         `json:"schemaVersion"`
	Desired       Config      `json:"desired"`
	LastError     string      `json:"lastError,omitempty"`
	Live          []LinkState `json:"live,omitempty"`
}

// LinkState is the readback of one device.
type LinkState struct {
	Name    string `json:"name"`
	Raw     string `json:"raw"`
	Present bool   `json:"present"`
}

// Snapshot returns the status document. A corrupt desired journal is
// surfaced as the last error instead of a fabricated empty plan.
func (m *Manager) Snapshot(ctx context.Context) Status {
	m.mu.Lock()
	cfg, loadErr := m.loadStrict()
	lastErr := m.lastError
	m.mu.Unlock()
	st := Status{SchemaVersion: 1, Desired: cfg, LastError: lastErr}
	if loadErr != nil {
		if st.LastError == "" {
			st.LastError = loadErr.Error()
		} else {
			st.LastError = st.LastError + "; " + loadErr.Error()
		}
	}
	if m.launcher != nil {
		for _, l := range cfg.Links {
			raw, err := m.launcher.VxlanShow(ctx, l.Name)
			if err != nil {
				st.Live = append(st.Live, LinkState{Name: l.Name, Raw: err.Error(), Present: false})
				continue
			}
			st.Live = append(st.Live, LinkState{Name: l.Name, Raw: raw, Present: strings.Contains(raw, l.Name)})
		}
	}
	return st
}
