// agent/wifi_control.go: the Wi-Fi control plane inside the privileged
// Agent.
//
// The host owns the full AP lifecycle end to end: the configured plan
// persists in the Agent state directory, apply validates the plan
// against the real radio capability, resolves passphrases from the
// vault (plaintext never leaves the agent's memory except into the
// 0600 rendered config), installs the hostapd configuration, drives
// the managed unit and verifies the readback. A failed apply rolls the
// configuration and the unit state back byte-for-byte and reports the
// honest reason.
//
// A capability the host cannot run is reported as unsupported with its
// reason; the operator never sees a toggle the radio cannot honour.
package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/hostapd"
	"github.com/CrazyDuckLab/DuckOS/internal/vault"
	"github.com/CrazyDuckLab/DuckOS/internal/wifi"
)

// WifiTopologyPath is the Agent IPC route for the configured plan.
const WifiTopologyPath = "/agent/v1/wifi/topology"

// WifiApplyPath is the Agent IPC route that converges the runtime to
// the persisted plan.
const WifiApplyPath = "/agent/v1/wifi/apply"

// WifiConfirmPath and WifiRollbackPath operate on the pending
// journal-first radio transaction.
const (
	WifiConfirmPath  = "/agent/v1/wifi/confirm"
	WifiRollbackPath = "/agent/v1/wifi/rollback"
)

// WifiApplyTimeout bounds one full apply round.
const WifiApplyTimeout = 30 * time.Second

// WifiServiceBoundary is the lifecycle surface of the managed
// hostapd unit. The production implementation is *hostapd.ServiceHost;
// tests inject fakes.
type WifiServiceBoundary interface {
	Observe(ctx context.Context) (hostapd.Snapshot, error)
	WriteConfig(conf []byte) (previous []byte, existed bool, err error)
	RestoreConfig(previous []byte, existed bool) error
	CurrentConfig() ([]byte, bool, error)
	ReloadOrTryRestart(ctx context.Context) (hostapd.Snapshot, error)
	SetActive(ctx context.Context, active bool) (hostapd.Snapshot, error)
	BinaryInstalled() bool
}

// WifiSecretResolver is the narrow vault seam the AP gate needs.
type WifiSecretResolver interface {
	Resolve(ctx context.Context, ref vault.Reference) ([]byte, error)
}

// WifiStationSource observes associated stations for one interface.
// Without a source the status reports zero stations honestly.
type WifiStationSource interface {
	Stations(ctx context.Context, iface string) ([]hostapd.Station, error)
}

// WifiControlHost is the mutating Wi-Fi host.
type WifiControlHost struct {
	mu sync.Mutex
	// RequireSafeApply refuses immediate production activation until the canonical
	// network transaction includes AP topology, LAN attachment and recovery.
	RequireSafeApply bool
	// Dir is the Agent state directory holding wifi-topology.json.
	Dir string
	// Secrets resolves AP passphrases from the vault. Production
	// wiring passes the vault resolver; tests inject fakes.
	Secrets WifiSecretResolver
	// Service is the managed hostapd unit boundary. Nil on hosts
	// without the privileged runtime (honest unsupported).
	Service WifiServiceBoundary
	// Prober reports the real radio capability.
	Prober WifiProber
	// Stations observes associated clients (iw station dump).
	Stations WifiStationSource
	// Access authorizes operator mutations (ConfigureNetwork).
	Access UPnPAccess
	// Bridges reports the LAN bridge interface ids of the current
	// journaled network configuration. Production wiring reads the
	// agent network journal; a nil seam means the host cannot verify
	// LAN attachment and APs keep the legacy unattached default.
	Bridges func() []string
	// now is the clock seam.
	now func() time.Time
}

// NewWifiControlHost wires the production host. service may be nil on
// non-privileged hosts; the surface then reports unsupported instead
// of pretending.
func NewWifiControlHost(dir string, secrets WifiSecretResolver, service WifiServiceBoundary, prober WifiProber, stations WifiStationSource) *WifiControlHost {
	return &WifiControlHost{RequireSafeApply: true, Dir: dir, Secrets: secrets, Service: service, Prober: prober, Stations: stations, now: time.Now}
}

// gateResult is the per-AP verdict.
type gateResult struct {
	runnable bool
	health   wifi.Health
	reason   string
	pass     string // resolved passphrase bytes (already cleared? no: needed for render)
}

// gate checks one AP against the real capability. The verdicts map to
// the canonical health model:
//
//	unsupported — the host cannot run it (no radio, band, security)
//	conflicted  — the AP binds a different interface than present
//	enabled     — runnable plan the runtime should converge to
func (h *WifiControlHost) gate(ctx context.Context, cap wifi.Capability, ap wifi.AP) (gateResult, error) {
	if ap.Security == wifi.SecurityWPA3Enterprise {
		return gateResult{health: wifi.HealthUnsupported, reason: "enterprise security requires a RADIUS configuration surface that V1 does not expose yet"}, nil
	}
	if !cap.Supported {
		reason := cap.Reason
		if reason == "" {
			reason = "no wireless capability reported"
		}
		return gateResult{health: wifi.HealthUnsupported, reason: reason}, nil
	}
	if h.Service == nil || !h.Service.BinaryInstalled() {
		return gateResult{health: wifi.HealthUnsupported, reason: "hostapd runtime is not installed"}, nil
	}
	if ap.Interface == "" {
		ap.Interface = cap.Interface
	}
	if ap.Interface != "" && cap.Interface != "" && ap.Interface != cap.Interface {
		return gateResult{health: wifi.HealthConflicted, reason: fmt.Sprintf("radio %s is not present; %s is the AP-capable interface", ap.Interface, cap.Interface)}, nil
	}
	if len(cap.Bands) > 0 {
		found := false
		for _, b := range cap.Bands {
			if b == ap.Band {
				found = true
				break
			}
		}
		if !found {
			return gateResult{health: wifi.HealthUnsupported, reason: fmt.Sprintf("band %s is not served by the present radio", ap.Band)}, nil
		}
	}
	if ap.Security != wifi.SecurityOpen {
		if h.Secrets == nil {
			return gateResult{health: wifi.HealthUnsupported, reason: "vault is not wired; passphrases cannot be resolved"}, nil
		}
		ref, err := parseVaultRef(ap.PassphraseRef)
		if err != nil {
			return gateResult{health: wifi.HealthUnsupported, reason: "passphrase reference is not a canonical vault reference"}, nil
		}
		plain, err := h.Secrets.Resolve(ctx, ref)
		if err != nil {
			return gateResult{health: wifi.HealthUnsupported, reason: "passphrase reference does not resolve (revoked or missing)"}, nil
		}
		defer clear(plain)
		if len(plain) < 8 || len(plain) > 63 || strings.ContainsAny(string(plain), "\r\n\x00|") {
			return gateResult{health: wifi.HealthUnsupported, reason: "stored passphrase length is outside the 8..63 printable range"}, nil
		}
		return gateResult{runnable: true, health: wifi.HealthEnabled, pass: string(plain)}, nil
	}
	return gateResult{runnable: true, health: wifi.HealthEnabled}, nil
}

var wifiVaultID = regexp.MustCompile(`^[0-9a-f]{32}$`)

func parseVaultRef(raw string) (vault.Reference, error) {
	var ref vault.Reference
	dec := json.NewDecoder(bytes.NewReader([]byte(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&ref); err != nil {
		return ref, err
	}
	if dec.Decode(new(any)) != io.EOF || ref.Purpose != "wifi-ap" || !wifiVaultID.MatchString(ref.ID) || !wifiVaultID.MatchString(ref.Revision) || !wifiVaultID.MatchString(ref.KeyID) {
		return vault.Reference{}, errors.New("wifi: invalid purpose-bound vault reference")
	}
	return ref, nil
}

// mapAP converts the canonical AP into a hostapd BSS with the resolved
// passphrase material and the validated LAN bridge attachment.
func mapAP(ap wifi.AP, pass, bridge string) hostapd.BSS {
	sec := hostapd.SecWPA2Personal
	switch ap.Security {
	case wifi.SecurityOpen:
		sec = hostapd.SecOpen
	case wifi.SecurityWPA3SAE:
		sec = hostapd.SecWPA3Personal
	case wifi.SecurityWPA2WPA3:
		sec = hostapd.SecWPA2WPA3Mixed
	}
	bss := hostapd.BSS{
		Name:       bssNameFor(ap),
		Interface:  bssIfaceFor(ap),
		Driver:     "nl80211",
		SSID:       ap.SSID,
		Band:       hostapd.Band(ap.Band),
		Channel:    ap.Channel,
		Security:   sec,
		Passphrase: pass,
		Bridge:     bridge,
		HideESSID:  ap.Hidden,
	}
	if ap.Security == wifi.SecurityWPA3SAE || ap.Security == wifi.SecurityWPA2WPA3 {
		bss.IEE80211w = 1 // PMF required for SAE peers, optional in mixed
		if ap.Security == wifi.SecurityWPA3SAE {
			bss.IEE80211w = 2
		}
	}
	return bss
}

// bssNameFor derives the bounded hostapd BSS name from the AP id.
func bssNameFor(ap wifi.AP) string { return "ap-" + ap.ID }

// bssIfaceFor pins the radio interface; the capability gate has
// already verified the interface matches the present radio.
func bssIfaceFor(ap wifi.AP) string {
	if ap.Interface != "" {
		return ap.Interface
	}
	return "uap0"
}

// bridgeForAP resolves the LAN attachment. An explicit ap.Bridge is
// checked against the network plan first (resolveAPBridge), so this
// resolver only fills the legacy default: when the network layer
// exposes exactly one bridge, the AP attaches to it; otherwise the
// AP stays unattached (the pre-RC3 behavior for hosts without the
// network seam).
func bridgeForAP(ap wifi.AP, bridges []string) string {
	if ap.Bridge != "" {
		return ap.Bridge
	}
	if len(bridges) == 1 {
		return bridges[0]
	}
	return ""
}

// resolveAPBridge validates the LAN attachment of one AP against the
// current network plan. Fail-closed: an explicit unknown bridge and a
// default attachment with an ambiguous (multi-bridge) plan are both
// refused, so a radio never comes up detached from the LAN by
// accident.
func resolveAPBridge(ap wifi.AP, bridges []string) (string, error) {
	if ap.Bridge != "" {
		for _, b := range bridges {
			if b == ap.Bridge {
				return ap.Bridge, nil
			}
		}
		return "", fmt.Errorf("bridge %s does not exist in the network plan", ap.Bridge)
	}
	switch len(bridges) {
	case 0:
		// Without the network seam or without bridges the AP keeps
		// the legacy unattached default; the operator was warned in
		// the UI and the runtime is still honest about it.
		return "", nil
	case 1:
		return bridges[0], nil
	default:
		return "", fmt.Errorf("network plan has %d LAN bridges; the AP needs an explicit bridge", len(bridges))
	}
}

// bridgeList reads the seam safely.
func (h *WifiControlHost) bridgeList() []string {
	if h.Bridges == nil {
		return nil
	}
	return h.Bridges()
}

// SetTopology validates and persists the configured plan. It never
// touches the runtime: convergence happens only on Apply.
func (h *WifiControlHost) SetTopology(t wifi.Topology) error {
	if h.Dir == "" {
		return errors.New("wifi: state directory is not wired")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return wifi.SaveTopology(h.Dir, t)
}

// LoadTopology returns the persisted plan honestly: a corrupt file is
// an error, never an empty plan.
func (h *WifiControlHost) LoadTopology() (wifi.Topology, error) {
	return wifi.LoadTopology(h.Dir)
}

// Apply converges the managed unit to the persisted plan and returns
// the fresh runtime status. Every failure restores the previous
// configuration and unit state before reporting.
func (h *WifiControlHost) Apply(ctx context.Context) (wifi.Status, error) {
	if h.RequireSafeApply {
		st, err := h.Wifi(ctx)
		if err != nil {
			return st, err
		}
		return st, ErrRadioSafeApply
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, WifiApplyTimeout)
	defer cancel()
	st, _, err := h.apply(ctx)
	return st, err
}

// Wifi assembles the runtime view. It satisfies the read-only
// WifiObserver contract and doubles as the status poll: convergence is
// idempotent, so the UI can never show a plan the runtime has not
// adopted.
var ErrRadioSafeApply = errors.New("radio activation requires canonical Safe Apply and a qualified privileged runtime")

// Wifi is observation only. It never resolves secrets, writes config or starts,
// stops or reloads services. Enabled intent is not runtime verification.
func (h *WifiControlHost) Wifi(ctx context.Context) (wifi.Status, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	st := wifi.Status{Topology: wifi.Topology{SchemaVersion: wifi.SchemaVersion}, Health: map[string]wifi.Health{}, Stations: map[string]int{}, ProbedAt: time.Now().Unix(), ApplyAvailable: !h.RequireSafeApply}
	if h.RequireSafeApply {
		st.ApplyReason = ErrRadioSafeApply.Error()
	}
	cap, _, err := h.Prober.Detect(ctx)
	if err != nil {
		cap = wifi.Capability{Supported: false, Reason: "capability probe failed"}
	}
	st.Capability = cap
	top, err := h.LoadTopology()
	if errors.Is(err, os.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		st.LastError = "persisted Wi-Fi plan is unreadable"
		return st, nil
	}
	st.Topology = top
	st.HasAPs = len(top.APs)
	if h.Service != nil {
		snap, err := h.Service.Observe(ctx)
		if err != nil {
			st.LastError = "hostapd observation unavailable"
		} else {
			st.RuntimeActive = snap.Active
		}
	}
	for _, ap := range top.APs {
		switch {
		case !ap.Enabled:
			st.Health[ap.ID] = wifi.HealthDisabled
		case !cap.Supported || h.Service == nil:
			st.Health[ap.ID] = wifi.HealthUnsupported
		default:
			st.Health[ap.ID] = wifi.HealthConflicted
		}
	}
	h.observeStations(ctx, &st, top, cap)
	return st, nil
}

// apply is the shared engine behind Apply and Status: it converges
// when the plan disagrees with the runtime and always returns the
// observed status. Convergence is deliberately idempotent: a status
// poll and an operator "Apply" run the same path, so the UI can never
// show a plan the runtime has not adopted.
func (h *WifiControlHost) apply(ctx context.Context) (wifi.Status, bool, error) {
	top, err := h.LoadTopology()
	if err != nil {
		status := wifi.Status{
			Topology: wifi.Topology{SchemaVersion: wifi.SchemaVersion},
			Health:   map[string]wifi.Health{},
			Stations: map[string]int{},
			ProbedAt: time.Now().Unix(),
		}
		if !errors.Is(err, os.ErrNotExist) {
			status.LastError = "persisted Wi-Fi plan is unreadable"
			return status, false, err
		}
		// Never configured: converge to "no service" honestly —
		// including removing any stale rendered config that carries
		// secret material from an earlier plan.
		if h.Service != nil {
			if cerr := h.convergeNone(ctx); cerr != nil {
				status.LastError = boundedStatusReason("cleanup without a configured plan failed: " + cerr.Error())
				return status, false, nil
			}
		}
		return status, false, nil
	}
	return h.applyTopology(ctx, top)
}

// applyTopology converges the runtime to an explicit topology. It is
// the engine behind the legacy inline apply and the journal-first
// wifiApplyAdapter: the journal feeds the candidate document, this
// method does the gated convergence.
func (h *WifiControlHost) applyTopology(ctx context.Context, top wifi.Topology) (wifi.Status, bool, error) {
	nowFn := h.now
	if nowFn == nil {
		nowFn = time.Now
	}
	now := nowFn()
	status := wifi.Status{
		Topology: wifi.Topology{SchemaVersion: wifi.SchemaVersion},
		Health:   map[string]wifi.Health{},
		Stations: map[string]int{},
		ProbedAt: now.Unix(),
	}
	cap, _, probeErr := h.Prober.Detect(ctx)
	if probeErr != nil {
		cap = wifi.Capability{Supported: false, Reason: "capability probe failed"}
	}
	status.Capability = cap
	if cap.Valid() != nil {
		cap = wifi.Capability{Supported: false, Reason: "capability probe returned an invalid report"}
		status.Capability = cap
	}

	bridges := h.bridgeList()
	status.Topology = top
	status.HasAPs = len(top.APs)

	// Gate every AP.
	runnable := make([]hostapd.BSS, 0, len(top.APs))
	for _, ap := range top.APs {
		if !ap.Enabled {
			status.Health[ap.ID] = wifi.HealthDisabled
			continue
		}
		g, gerr := h.gate(ctx, cap, ap)
		if gerr != nil {
			status.Health[ap.ID] = wifi.HealthUnsupported
			status.LastError = boundedStatusReason(gerr.Error())
			continue
		}
		status.Health[ap.ID] = g.health
		if g.health == wifi.HealthUnsupported || g.health == wifi.HealthConflicted {
			continue
		}
		if ap.Interface == "" {
			ap.Interface = cap.Interface
		}
		bridge, berr := resolveAPBridge(ap, bridges)
		if berr != nil {
			status.Health[ap.ID] = wifi.HealthConflicted
			status.LastError = boundedStatusReason(berr.Error())
			continue
		}
		runnable = append(runnable, mapAP(ap, g.pass, bridge))
	}

	if h.Service == nil {
		status.LastError = boundedStatusReason("privileged hostapd boundary is not wired on this host")
		return status, false, nil
	}

	// Unsupported members must not silently remove a previously running AP.
	for _, ap := range top.APs {
		if ap.Enabled && status.Health[ap.ID] != wifi.HealthEnabled {
			status.LastError = "one or more APs cannot be applied; runtime left unchanged"
			return status, false, errors.New(status.LastError)
		}
	}
	if len(runnable) > 1 {
		status.LastError = "multiple AP interfaces require a qualified virtual-radio and LAN attachment workflow"
		return status, false, errors.New(status.LastError)
	}
	// Converge.
	var appliedErr error
	if len(runnable) == 0 {
		appliedErr = h.convergeNone(ctx)
	} else {
		conf, rerr := hostapd.Render(hostapd.Config{BSSes: runnable})
		if rerr != nil {
			appliedErr = fmt.Errorf("hostapd configuration render failed: %w", rerr)
		} else {
			appliedErr = h.converge(ctx, []byte(conf))
		}
	}
	if appliedErr != nil {
		// Mark runnable APs conflicted: the plan is valid but the
		// runtime disagrees, and the reason is honest.
		for _, ap := range top.APs {
			if status.Health[ap.ID] == wifi.HealthEnabled {
				status.Health[ap.ID] = wifi.HealthConflicted
			}
		}
		status.LastError = boundedStatusReason(appliedErr.Error())
		return status, false, appliedErr
	}

	// Observe stations per AP interface.
	h.observeStations(ctx, &status, top, cap)
	return status, true, nil
}

// PreflightCandidate validates an explicit topology against the real
// capability and the network plan without mutating anything: every
// enabled AP must gate to runnable with a resolvable LAN bridge, and
// the deterministic render must succeed. It is the journal-first
// Preflight/Verify engine; passphrases are resolved in memory only.
func (h *WifiControlHost) PreflightCandidate(ctx context.Context, top wifi.Topology) ([]hostapd.BSS, error) {
	return h.renderCandidateBSS(ctx, top)
}

// renderCandidate renders the hostapd configuration the candidate
// plan must produce, or "" when the plan carries no runnable AP.
func (h *WifiControlHost) renderCandidate(ctx context.Context, top wifi.Topology) ([]byte, error) {
	bsses, err := h.renderCandidateBSS(ctx, top)
	if err != nil {
		return nil, err
	}
	if len(bsses) == 0 {
		return nil, nil
	}
	conf, err := hostapd.Render(hostapd.Config{BSSes: bsses})
	if err != nil {
		return nil, fmt.Errorf("hostapd configuration render failed: %w", err)
	}
	return []byte(conf), nil
}

// renderCandidateBSS runs the full gate for one plan: capability,
// per-AP verdicts, LAN bridge attachment. The same fail-closed rules
// as applyTopology hold — any enabled-but-unsupported AP aborts.
func (h *WifiControlHost) renderCandidateBSS(ctx context.Context, top wifi.Topology) ([]hostapd.BSS, error) {
	cap, _, probeErr := h.Prober.Detect(ctx)
	if probeErr != nil {
		cap = wifi.Capability{Supported: false, Reason: "capability probe failed"}
	}
	if cap.Valid() != nil {
		cap = wifi.Capability{Supported: false, Reason: "capability probe returned an invalid report"}
	}
	bridges := h.bridgeList()
	runnable := make([]hostapd.BSS, 0, len(top.APs))
	for _, ap := range top.APs {
		if !ap.Enabled {
			continue
		}
		g, gerr := h.gate(ctx, cap, ap)
		if gerr != nil {
			return nil, gerr
		}
		if g.health != wifi.HealthEnabled {
			return nil, fmt.Errorf("AP %s cannot be applied: %s", ap.ID, g.reason)
		}
		if ap.Interface == "" {
			ap.Interface = cap.Interface
		}
		bridge, berr := resolveAPBridge(ap, bridges)
		if berr != nil {
			return nil, berr
		}
		runnable = append(runnable, mapAP(ap, g.pass, bridge))
	}
	if h.Service == nil {
		return nil, errors.New("privileged hostapd boundary is not wired on this host")
	}
	if len(runnable) > 1 {
		return nil, errors.New("multiple AP interfaces require a qualified virtual-radio and LAN attachment workflow")
	}
	return runnable, nil
}

// converge installs conf and drives the unit to running, rolling back
// on any disagreement.
func (h *WifiControlHost) converge(ctx context.Context, conf []byte) error {
	before, err := h.Service.Observe(ctx)
	if err != nil {
		return fmt.Errorf("unit observation failed before apply: %w", err)
	}
	previous, existed, err := h.Service.WriteConfig(conf)
	if err != nil {
		return fmt.Errorf("configuration install failed: %w", err)
	}
	rollback := func(cause error) error {
		if rerr := h.Service.RestoreConfig(previous, existed); rerr != nil {
			return fmt.Errorf("%v (rollback also failed: %v)", cause, rerr)
		}
		rollbackCtx, cancel := context.WithTimeout(context.Background(), WifiApplyTimeout)
		defer cancel()
		if before.Active {
			if _, rerr := h.Service.ReloadOrTryRestart(rollbackCtx); rerr != nil {
				return fmt.Errorf("%v (rollback reload failed: %v)", cause, rerr)
			}
		} else {
			if _, rerr := h.Service.SetActive(rollbackCtx, false); rerr != nil {
				return fmt.Errorf("%v (rollback stop failed: %v)", cause, rerr)
			}
		}
		return cause
	}
	var snap hostapd.Snapshot
	if before.Active {
		snap, err = h.Service.ReloadOrTryRestart(ctx)
	} else {
		snap, err = h.Service.SetActive(ctx, true)
	}
	if err != nil {
		return rollback(fmt.Errorf("unit activation failed: %w", err))
	}
	if !snap.Active {
		return rollback(errors.New("unit readback is not running after activation"))
	}
	return nil
}

// convergeNone stops the unit when no runnable AP remains and removes
// the rendered secret material.
func (h *WifiControlHost) convergeNone(ctx context.Context) error {
	snap, err := h.Service.Observe(ctx)
	if err != nil {
		return fmt.Errorf("unit observation failed: %w", err)
	}
	_, existed, readErr := h.Service.CurrentConfig()
	if readErr != nil {
		return errors.New("hostapd configuration cannot be read before cleanup")
	}
	if existed {
		if rerr := h.Service.RestoreConfig(nil, false); rerr != nil {
			return fmt.Errorf("configuration cleanup failed: %w", rerr)
		}
	}
	if snap.Active {
		if _, err := h.Service.SetActive(ctx, false); err != nil {
			return fmt.Errorf("unit stop failed: %w", err)
		}
	}
	return nil
}

// observeStations fills the per-AP station counts from the live
// radio. Failures degrade to zero counts with a bounded note.
func (h *WifiControlHost) observeStations(ctx context.Context, status *wifi.Status, top wifi.Topology, cap wifi.Capability) {
	if h.Stations == nil || !cap.Supported || cap.Interface == "" {
		return
	}
	raw, err := h.Stations.Stations(ctx, cap.Interface)
	if err != nil {
		status.LastError = boundedStatusReason("station observation failed: " + err.Error())
		return
	}
	byIface := map[string]string{}
	for _, ap := range top.APs {
		status.Stations[ap.ID] = 0
		ifname := bssIfaceFor(ap)
		byIface[ifname] = ap.ID
	}
	for _, s := range raw {
		apID, ok := byIface[s.BSS]
		if !ok {
			continue
		}
		status.Stations[apID]++
	}
}

// StationList returns the canonical station records for the current
// plan (used by the API read surface).
func (h *WifiControlHost) StationList(ctx context.Context) ([]wifi.Station, error) {
	top, err := h.LoadTopology()
	if err != nil {
		return nil, err
	}
	cap, _, err := h.Prober.Detect(ctx)
	if err != nil || !cap.Supported || cap.Interface == "" || h.Stations == nil {
		return []wifi.Station{}, nil
	}
	raw, err := h.Stations.Stations(ctx, cap.Interface)
	if err != nil {
		return []wifi.Station{}, nil
	}
	byIface := map[string]string{}
	for _, ap := range top.APs {
		byIface[bssIfaceFor(ap)] = ap.ID
	}
	out := make([]wifi.Station, 0, len(raw))
	for _, s := range raw {
		apID, ok := byIface[s.BSS]
		if !ok {
			continue
		}
		st := wifi.Station{
			ID:          stationIDFor(s.MAC),
			APID:        apID,
			MAC:         strings.ToLower(s.MAC),
			SignalDbm:   s.Signal,
			ConnectedAt: s.ConnectedAt.Unix(),
		}
		if st.Valid() != nil {
			continue
		}
		out = append(out, st)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].MAC < out[j].MAC })
	return out, nil
}

// stationIDFor derives a canonical bounded id from a MAC.
func stationIDFor(mac string) string {
	clean := strings.ToLower(strings.ReplaceAll(mac, ":", ""))
	if len(clean) > 14 {
		clean = clean[:14]
	}
	return "st-" + clean
}

func boundedStatusReason(s string) string {
	if len(s) > 240 {
		s = s[:240]
	}
	return s
}
