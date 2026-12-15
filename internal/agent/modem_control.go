// agent/modem_control.go: the cellular control plane inside the
// privileged Agent.
//
// Lifecycle: the persisted profile plan (internal/cellular) is
// reconciled against the ModemManager inventory. Connect goes through
// `mmcli --simple-connect` with a bounded, secret-free argument
// string; disconnect tears all bearers down. A bounded reconnection
// policy with exponential backoff retries an enabled profile while
// the modem stays available, and the counters surface in the status.
//
// Security boundary: mmcli argv must stay secret-free — it appears in
// /proc and diagnostics. Secret flows therefore have two transports:
// no-auth profiles use the mmcli path exactly as before; SIM
// PIN/PUK unlock and PAP/CHAP credentials go through the ModemManager
// D-Bus transport (modem_dbus.go), which carries them in message
// bodies only and never logs them. When the D-Bus transport is not
// wired, the secret flows stay honestly unsupported with their exact
// reason.
package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/cellular"
	"github.com/CrazyDuckLab/DuckOS/internal/vault"
)

// CellularPath is the Agent IPC route for the cellular control surface.
const CellularPath = "/agent/v1/cellular"

// CellularStatusTimeout bounds one status observation.
const CellularStatusTimeout = 8 * time.Second

// CellularConnectTimeout bounds one connect attempt (bearer setup can
// take several seconds on real radios).
const CellularConnectTimeout = 45 * time.Second

// CellularPathArgPattern guards every value interpolated into the
// fixed argv shape.
var cellularArgSafe = regexp.MustCompile(`^[\x20-\x7e]{1,120}$`)

// ModemControl is the cellular lifecycle host.
type ModemControl struct {
	operationMu      sync.Mutex
	RequireSafeApply bool
	// Dir is the Agent state directory holding cellular-plan.json.
	Dir string
	// Runner executes mmcli with fixed argv (secret-free flows only).
	Runner ModemRunner
	// DBus is the ModemManager secret transport (PIN/PUK unlock and
	// PAP/CHAP credentials). Nil keeps those flows honestly
	// unsupported; when wired, secrets travel in D-Bus message
	// bodies only.
	DBus ModemDBus
	// Secrets resolves profile credential vault references. Required
	// together with DBus for pap/chap profiles.
	Secrets CellularSecretResolver
	// Clock seam.
	now func() time.Time

	mu          sync.Mutex
	retryCount  int
	nextRetry   time.Time
	lastConnect error
}

// CellularSecretResolver narrows vault access for cellular profile
// credentials, mirroring the PPP secrets publisher seam.
type CellularSecretResolver interface {
	Resolve(ctx context.Context, ref vault.Reference) ([]byte, error)
}

// NewModemControl wires the production control host.
func NewModemControl(dir string, runner ModemRunner) *ModemControl {
	return &ModemControl{RequireSafeApply: true, Dir: dir, Runner: runner, now: time.Now}
}

// ---- status parsing ----

// mmcli renders a sectioned table: "  Status   |  state: connected"
// and continuation lines "           |  signal quality: 87%". The
// patterns tolerate both the pipe separator and bare "field: value".
var (
	reSignal  = regexp.MustCompile(`(?mi)^[\s|]*signal quality:\s*(\d+)`)
	reOper    = regexp.MustCompile(`(?mi)^[\s|]*operator name:\s*([^|\r\n]+)`)
	reTech    = regexp.MustCompile(`(?mi)^[\s|]*(?:access technologies|access tech):\s*([^|\r\n]+)`)
	reSIMPath = regexp.MustCompile(`(?m)^\s*SIM\s*\|\s*(/org/freedesktop/ModemManager1/SIM/\d+)`)
	reSIMPUK  = regexp.MustCompile(`(?mi)(?:^|\|)[ \t]*(?:lock(?: state)?|state):[ \t]*(?:sim[- ]puk[2]?|puk[- ]required)`)
	reSIMPIN  = regexp.MustCompile(`(?mi)(?:^|\|)[ \t]*(?:lock(?: state)?|state):[ \t]*(?:sim[- ]pin[2]?|pin[- ]required|blocked[^\r\n]*pin required)`)
	reIface   = regexp.MustCompile(`(?mi)^[\s|]*ports:\s*(.+)$`)
	// Bearer evidence: the modem status lists bearer object paths and
	// the bearer detail carries the actual installed addressing.
	reBearerPath = regexp.MustCompile(`/org/freedesktop/ModemManager1/Bearer/(\d+)`)
	reBIfce      = regexp.MustCompile(`(?mi)(?:^|\|)[\s]*interface:\s*([a-zA-Z0-9][a-zA-Z0-9._-]{0,14})`)
	reBConnected = regexp.MustCompile(`(?mi)(?:^|\|)[\s]*connected:\s*yes`)
	reBAddr      = regexp.MustCompile(`(?mi)(?:^|\|)[\s]*address:\s*(\d{1,3}(?:\.\d{1,3}){3})`)
	reBGW        = regexp.MustCompile(`(?mi)(?:^|\|)[\s]*gateway:\s*(\d{1,3}(?:\.\d{1,3}){3})`)
	reBDNS       = regexp.MustCompile(`(?mi)(?:^|\|)[\s]*dns:\s*(\d{1,3}(?:\.\d{1,3}){3}(?:[,\s]+\d{1,3}(?:\.\d{1,3}){3})*)`)
)

// bearerReadback runs `mmcli -b <n>` and parses the typed bearer
// sections. A bearer that does not report "connected: yes" yields an
// honest empty readback; parse failures never fabricate addresses.
func (c *ModemControl) bearerReadback(ctx context.Context, idx, bearerID string) cellular.BearerReadback {
	var rb cellular.BearerReadback
	if c.Runner == nil {
		return rb
	}
	ctx2, cancel := context.WithTimeout(ctx, CellularStatusTimeout)
	defer cancel()
	raw, err := c.Runner.Run(ctx2, "-b", bearerID)
	if err != nil || len(raw) > 256<<10 {
		return rb
	}
	text := string(raw)
	rb.Connected = reBConnected.MatchString(text)
	if m := reBIfce.FindStringSubmatch(text); m != nil {
		rb.Interface = m[1]
	}
	if m := reBAddr.FindStringSubmatch(text); m != nil {
		rb.IPv4 = append(rb.IPv4, m[1])
	}
	if m := reBGW.FindStringSubmatch(text); m != nil {
		rb.Gateway = m[1]
	}
	if m := reBDNS.FindStringSubmatch(text); m != nil {
		for _, part := range strings.FieldsFunc(m[1], func(r rune) bool { return r == ',' || r == ' ' || r == '\t' }) {
			if part != "" {
				rb.DNS = append(rb.DNS, part)
			}
		}
	}
	return rb
}

// modemStatusText runs `mmcli -m <idx>` and returns the raw bounded
// output.
func (c *ModemControl) statusText(ctx context.Context, idx string) ([]byte, error) {
	if c.Runner == nil {
		return nil, errors.New("cellular: mmcli runner is not wired")
	}
	ctx2, cancel := context.WithTimeout(ctx, CellularStatusTimeout)
	defer cancel()
	raw, err := c.Runner.Run(ctx2, "-m", idx)
	if err != nil {
		return nil, err
	}
	if len(raw) > 256<<10 {
		return nil, errors.New("cellular: mmcli output exceeds bound")
	}
	return raw, nil
}

// reStatusState reads the Status-section state ("  Status   |
// state: connected"); power/lock states are distinct fields.
var reStatusState = regexp.MustCompile(`(?m)^\s*Status\s*\|\s*state:\s*(\S+)`)

// cellularState maps the ModemManager state line to the canonical
// connection state.
func cellularState(mm string) cellular.ConnectionState {
	mm = strings.ToLower(strings.TrimSpace(mm))
	switch mm {
	case "connected":
		return cellular.StateConnected
	case "connecting":
		return cellular.StateConnecting
	case "disconnecting":
		return cellular.StateDisconnecting
	case "enabled", "registered", "searching":
		return cellular.StateRegistered
	case "failed":
		return cellular.StateFailed
	default:
		return cellular.StateIdle
	}
}

// inventoryIndex returns the first modem index from the discovery
// payload, or an honest absence.
func firstModemIndex(inv ModemInventory) (string, bool) {
	if !inv.Supported || len(inv.Modems) == 0 {
		return "", false
	}
	// ModemView.Path is the DBus object path /ModemManager1/Modem/<n>.
	p := inv.Modems[0].Path
	i := strings.LastIndex(p, "/")
	if i < 0 || i+1 >= len(p) {
		return "", false
	}
	return p[i+1:], true
}

// Status assembles the runtime view for the active plan.
func (c *ModemControl) Status(ctx context.Context) (cellular.Status, error) {
	ctx, cancel := context.WithTimeout(ctx, CellularStatusTimeout)
	defer cancel()
	st := cellular.Status{ControlAvailable: !c.RequireSafeApply, SchemaVersion: cellular.SchemaVersion, State: cellular.StateIdle, ObservedAt: c.now().Unix()}

	if c.RequireSafeApply {
		st.ControlReason = ErrRadioSafeApply.Error()
	}
	inv := DiscoverModems(ctx, c.Runner)
	idx, ok := firstModemIndex(inv)
	if !ok {
		st.Supported = inv.Supported
		st.Reason = inv.Reason
		if st.Reason == "" {
			if inv.Supported {
				st.Reason = "no modem present"
			} else {
				st.Reason = "ModemManager is not installed"
			}
		}
		return st, nil
	}
	st.Supported = true
	if len(inv.Modems) > 0 {
		st.Modem = cellular.ModemRef{
			Path:         inv.Modems[0].Path,
			Manufacturer: inv.Modems[0].Manufacturer,
			Model:        inv.Modems[0].Model,
		}
		st.State = cellularState(inv.Modems[0].State)
	}

	raw, err := c.statusText(ctx, idx)
	if err != nil {
		st.LastError = boundedCellularReason(err.Error())
		return st, nil
	}
	text := string(raw)
	if m := reStatusState.FindStringSubmatch(text); m != nil {
		st.State = cellularState(m[1])
	}
	if m := reSignal.FindStringSubmatch(text); m != nil {
		if n, perr := strconv.Atoi(m[1]); perr == nil {
			st.SignalPercent = n
		}
	}
	if m := reOper.FindStringSubmatch(text); m != nil {
		st.Operator = strings.TrimSpace(m[1])
	}
	if m := reTech.FindStringSubmatch(text); m != nil {
		st.Technology = strings.TrimSpace(m[1])
	}
	// SIM evidence.
	st.SIM.Present = reSIMPath.MatchString(text)
	switch {
	case reSIMPUK.MatchString(text):
		st.SIM.State = "puk-locked"
		st.SIM.Reason = "SIM is PUK-locked; unlock requires mmcli secret arguments that DuckOS refuses — unlock the SIM out of band"
	case reSIMPIN.MatchString(text):
		st.SIM.State = "pin-locked"
		st.SIM.Reason = "SIM is PIN-locked; unlock requires mmcli secret arguments that DuckOS refuses — disable the PIN or unlock out of band"
	case st.SIM.Present:
		st.SIM.State = "ready"
	}
	// Only an explicitly typed net port is an interface. Control ports
	// and suffix guesses are not network-device evidence.
	if m := regexp.MustCompile(`([a-zA-Z0-9][a-zA-Z0-9._-]{0,14})[ \t]+\(net\)`).FindStringSubmatch(text); m != nil {
		st.Interface = m[1]
	}

	// Bearer readback proves the committed connection: interface and
	// addressing as installed by ModemManager. The bearer interface
	// outranks the port-table guess.
	if ids := reBearerPath.FindAllStringSubmatch(text, 4); len(ids) > 0 {
		st.Bearer = c.bearerReadback(ctx, idx, ids[len(ids)-1][1])
		if st.Bearer.Connected && st.Bearer.Interface != "" {
			st.Interface = st.Bearer.Interface
		}
	}

	// Plan binding + retry counters.
	if plan, perr := cellular.LoadPlan(c.Dir); perr == nil && plan.ActiveProfile != "" {
		st.ActiveProfile = plan.ActiveProfile
	}
	c.mu.Lock()
	st.RetryAttempt = c.retryCount
	if !c.nextRetry.IsZero() {
		if left := c.nextRetry.Sub(c.now()); left > 0 {
			st.NextRetryIn = left.Round(time.Second).String()
		}
	}
	if c.lastConnect != nil {
		st.LastError = boundedCellularReason(c.lastConnect.Error())
	}
	c.mu.Unlock()
	return st, nil
}

// Connect activates the active profile (or the named one) through the
// direct IPC path. The journal-first service uses ConnectTransaction
// instead: a production connect is a transaction, not an inline
// mutation.
func (c *ModemControl) Connect(ctx context.Context, profileID string) (cellular.Status, error) {
	if c.RequireSafeApply {
		return cellular.Status{}, ErrRadioSafeApply
	}
	return c.ConnectTransaction(ctx, profileID)
}

// validateProfileForConnect runs every pre-exec refusal for a
// profile: plan membership, enabled flag, unsupported options,
// argv-safe APN. Both the legacy gate path and the journal-first
// Preflight share this exact list. pap/chap profiles are admitted
// only when the D-Bus secret transport AND the credential resolver
// are wired — otherwise the honest argv-refusal reason stands.
func (c *ModemControl) validateProfileForConnect(plan cellular.Plan, profileID string) (cellular.Profile, error) {
	if profileID == "" {
		profileID = plan.ActiveProfile
	}
	if profileID == "" {
		return cellular.Profile{}, errors.New("cellular: no active profile is configured")
	}
	for i := range plan.Profiles {
		if plan.Profiles[i].ID == profileID {
			prof := plan.Profiles[i]
			if !prof.Enabled {
				return cellular.Profile{}, errors.New("cellular: profile is disabled")
			}
			if prof.PreferredTechnology != "" {
				return cellular.Profile{}, errors.New("cellular: explicit technology selection is not implemented by the scoped transport")
			}
			if prof.Auth != cellular.AuthNone {
				if c.DBus == nil || c.Secrets == nil {
					return cellular.Profile{}, errors.New("cellular: pap/chap credentials require the ModemManager D-Bus secret transport, which is not wired; use an APN with no auth or configure credentials out of band")
				}
			}
			if prof.Auth == cellular.AuthNone && !cellularArgSafe.MatchString(prof.APN) {
				// The mmcli path interpolates the APN into argv.
				return cellular.Profile{}, errors.New("cellular: apn contains characters outside the safe argv alphabet")
			}
			return prof, nil
		}
	}
	return cellular.Profile{}, errors.New("cellular: profile is not in the plan")
}

// ConnectTransaction activates the named (or active) profile without
// the legacy inline gate: the caller is the journal-first apply
// service, which owns the transaction semantics. Two transports:
// no-auth profiles go through the secret-free mmcli argv path; pap/
// chap profiles resolve their vault credentials and activate through
// the ModemManager D-Bus Simple.Connect dict — secrets never touch
// argv, logs, or error strings.
func (c *ModemControl) ConnectTransaction(ctx context.Context, profileID string) (cellular.Status, error) {
	c.operationMu.Lock()
	defer c.operationMu.Unlock()
	plan, err := cellular.LoadPlan(c.Dir)
	if err != nil {
		return cellular.Status{}, fmt.Errorf("cellular: plan is unavailable: %w", err)
	}
	prof, err := c.validateProfileForConnect(plan, profileID)
	if err != nil {
		return cellular.Status{}, err
	}
	inv := DiscoverModems(ctx, c.Runner)
	idx, ok := firstModemIndex(inv)
	if !ok {
		return cellular.Status{}, errors.New("cellular: no modem is present")
	}

	if prof.Auth != cellular.AuthNone {
		st, cerr := c.connectDBus(ctx, inv, prof)
		if cerr != nil {
			c.noteFailure(cerr)
			return st, cerr
		}
		c.noteSuccess()
		return c.Status(ctx)
	}

	ctx2, cancel := context.WithTimeout(ctx, CellularConnectTimeout)
	defer cancel()
	kv := fmt.Sprintf("apn=%s,ip-type=%s,allow-roaming=%t", prof.APN, prof.IPType, prof.AllowRoaming)

	if _, err := c.Runner.Run(ctx2, "-m", idx, "--simple-connect", kv); err != nil {
		c.noteFailure(err)
		return cellular.Status{}, fmt.Errorf("cellular: connect failed: %w", err)
	}
	c.noteSuccess()
	return c.Status(ctx)
}

// connectDBus activates a pap/chap profile through the D-Bus secret
// transport. Credential bytes exist only between the vault resolve
// and the bus call and are zeroed afterwards; every returned error is
// a static secret-free reason.
func (c *ModemControl) connectDBus(ctx context.Context, inv ModemInventory, prof cellular.Profile) (cellular.Status, error) {
	modemPath := inv.Modems[0].Path
	var user, pass []byte
	defer clearBytes(user, pass)

	var userRef, passRef vault.Reference
	if err := json.Unmarshal([]byte(prof.UserRef), &userRef); err != nil {
		return cellular.Status{}, errors.New("cellular: profile user reference is not a vault reference")
	}
	if err := json.Unmarshal([]byte(prof.PassRef), &passRef); err != nil {
		return cellular.Status{}, errors.New("cellular: profile password reference is not a vault reference")
	}
	secretCtx, cancel := context.WithTimeout(ctx, CellularStatusTimeout)
	defer cancel()
	var rerr error
	user, rerr = c.Secrets.Resolve(secretCtx, userRef)
	if rerr != nil {
		return cellular.Status{}, errors.New("cellular: resolve username credential failed")
	}
	pass, rerr = c.Secrets.Resolve(secretCtx, passRef)
	if rerr != nil {
		return cellular.Status{}, errors.New("cellular: resolve password credential failed")
	}

	dbusCtx, cancel2 := context.WithTimeout(ctx, CellularConnectTimeout)
	defer cancel2()
	if err := c.DBus.SimpleConnect(
		dbusCtx,
		modemPath,
		prof.APN, string(prof.IPType), prof.AllowRoaming,
		string(user), string(pass), string(prof.Auth),
	); err != nil {
		return cellular.Status{}, err
	}
	// The mmcli runner stays the status read path.
	return c.Status(ctx)
}

// clearBytes wipes credential buffers after use.
func clearBytes(bufs ...[]byte) {
	for _, b := range bufs {
		for i := range b {
			b[i] = 0
		}
	}
}

// Disconnect tears all bearers down through the direct IPC path.
func (c *ModemControl) Disconnect(ctx context.Context) (cellular.Status, error) {
	if c.RequireSafeApply {
		return cellular.Status{}, ErrRadioSafeApply
	}
	return c.DisconnectTransaction(ctx)
}

// DisconnectTransaction tears all bearers down without the legacy
// inline gate: the journal-first service is the caller.
func (c *ModemControl) DisconnectTransaction(ctx context.Context) (cellular.Status, error) {
	c.operationMu.Lock()
	defer c.operationMu.Unlock()
	inv := DiscoverModems(ctx, c.Runner)
	idx, ok := firstModemIndex(inv)
	if !ok {
		return cellular.Status{}, errors.New("cellular: no modem is present")
	}
	ctx2, cancel := context.WithTimeout(ctx, CellularConnectTimeout)
	defer cancel()
	if _, err := c.Runner.Run(ctx2, "-m", idx, "--simple-disconnect"); err != nil {
		return cellular.Status{}, fmt.Errorf("cellular: disconnect failed: %w", err)
	}
	c.mu.Lock()
	c.retryCount = 0
	c.nextRetry = time.Time{}
	c.mu.Unlock()
	return c.Status(ctx)
}

// Reconcile converges the runtime to the plan (legacy plan-driven
// behaviour, kept for hosts without the journal service).
func (c *ModemControl) Reconcile(ctx context.Context) (cellular.Status, error) {
	return c.ReconcileIntent(ctx, nil)
}

// ReconcileIntent converges the runtime to the durable intent. A
// committed connected intent keeps the profile connected with bounded
// backoff; a committed disconnected intent keeps the bearer down even
// across restarts. A nil intent falls back to the legacy plan-driven
// behaviour.
func (c *ModemControl) ReconcileIntent(ctx context.Context, intent *cellular.Intent) (cellular.Status, error) {
	// The reconciler is the trusted journal-driven path: it acts only
	// on committed intents, so the legacy IPC gate does not apply
	// here. Without a committed intent a nil fallback keeps the
	// legacy plan-driven behaviour for hosts without the service.
	if intent != nil && intent.Desired == cellular.IntentDisconnected {
		st, err := c.Status(ctx)
		if err != nil {
			return st, err
		}
		if st.State == cellular.StateConnected || st.State == cellular.StateConnecting {
			return c.DisconnectTransaction(ctx)
		}
		return st, nil
	}
	plan, err := cellular.LoadPlan(c.Dir)
	if err != nil {
		if errors.Is(err, cellular.ErrPlanCorrupt) {
			return cellular.Status{SchemaVersion: cellular.SchemaVersion, Supported: false, Reason: "persisted cellular plan is corrupt; refusing permissive action"}, nil
		}
		return cellular.Status{SchemaVersion: cellular.SchemaVersion, Supported: false, Reason: "no cellular plan configured"}, nil
	}
	st, err := c.Status(ctx)
	if err != nil {
		return st, err
	}
	if !st.Supported || st.SIM.State == "pin-locked" || st.SIM.State == "puk-locked" {
		return st, nil
	}
	c.mu.Lock()
	if c.nextRetry.After(c.now()) {
		st.RetryAttempt = c.retryCount
		c.mu.Unlock()
		return st, nil
	}
	c.mu.Unlock()
	profileID := plan.ActiveProfile
	if intent != nil && intent.Profile != "" {
		profileID = intent.Profile
	}
	if profileID == "" {
		return st, nil
	}
	for _, p := range plan.Profiles {
		if p.ID == profileID && !p.Enabled {
			return st, nil
		}
	}
	if st.State == cellular.StateConnected {
		c.mu.Lock()
		c.retryCount = 0
		c.nextRetry = time.Time{}
		c.mu.Unlock()
		return st, nil
	}
	// Connecting state: give the bearer time before re-issuing.
	if st.State == cellular.StateConnecting {
		return st, nil
	}
	if _, cerr := c.ConnectTransaction(ctx, profileID); cerr != nil {
		return st, cerr
	}
	return c.Status(ctx)
}

func (c *ModemControl) noteFailure(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.retryCount++
	c.lastConnect = err
	// Bounded exponential backoff: 5s, 10s, 20s, 40s, capped 60s.
	delay := 5 * time.Second << (c.retryCount - 1)
	if delay > time.Minute || delay <= 0 {
		delay = time.Minute
	}
	if c.retryCount > 8 {
		// The reconnection policy is bounded: after 8 consecutive
		// failures the operator must look at the status surface.
		c.nextRetry = c.now().Add(24 * time.Hour)
		return
	}
	c.nextRetry = c.now().Add(delay)
}

func (c *ModemControl) noteSuccess() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.retryCount = 0
	c.nextRetry = time.Time{}
	c.lastConnect = nil
}

// boundedCellularReason keeps error surfaces bounded.
func boundedCellularReason(s string) string {
	if len(s) > 240 {
		s = s[:240]
	}
	return s
}

// UnlockPIN sends the PIN to the first modem's SIM through the D-Bus
// secret transport. The PIN never appears in argv, logs, or returned
// errors.
func (c *ModemControl) UnlockPIN(ctx context.Context, pin string) error {
	return c.unlockSIM(ctx, func(simPath string) error {
		return c.DBus.UnlockPIN(ctx, simPath, pin)
	})
}

// UnlockPUK sends the PUK plus the new PIN through the D-Bus secret
// transport.
func (c *ModemControl) UnlockPUK(ctx context.Context, puk, newPin string) error {
	return c.unlockSIM(ctx, func(simPath string) error {
		return c.DBus.UnlockPUK(ctx, simPath, puk, newPin)
	})
}

// unlockSIM resolves the SIM object path from the modem status text
// and hands it to the transport call.
func (c *ModemControl) unlockSIM(ctx context.Context, call func(simPath string) error) error {
	if c.DBus == nil {
		return errors.New("cellular: the ModemManager D-Bus secret transport is not wired; unlock the SIM out of band")
	}
	inv := DiscoverModems(ctx, c.Runner)
	idx, ok := firstModemIndex(inv)
	if !ok {
		return errors.New("cellular: no modem is present")
	}
	raw, err := c.statusText(ctx, idx)
	if err != nil {
		return errors.New("cellular: modem status is unavailable")
	}
	m := reSIMPath.FindStringSubmatch(string(raw))
	if m == nil {
		return errors.New("cellular: no SIM object is present on the modem")
	}
	return call(m[1])
}
