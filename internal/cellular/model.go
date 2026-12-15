// Package cellular owns the LTE/5G WAN model: connection profiles,
// the bounded lifecycle states and the honest capability report.
//
// Security contract: ModemManager exposes SIM PINs and APN passwords
// only as process arguments (mmcli) or D-Bus properties. DuckOS
// refuses secret-bearing argv unconditionally, so the software surface
// supports the no-PIN data-SIM path end to end and reports PIN-unlock
// and PAP/CHAP credentials as unsupported with their exact reason
// rather than leaking a secret into /proc. The capability report is
// the single source of truth for that boundary.
package cellular

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/CrazyDuckLab/DuckOS/internal/privatefile"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// SchemaVersion is the wire/JSON schema version.
const SchemaVersion = "1"

// Hard caps: a V1 router has at most one cellular modem and a handful
// of profiles.
const (
	MaxProfiles     = 8
	MaxAPNLen       = 100
	MaxNameLen      = 64
	MaxProfilesFile = 32 << 10
)

var idPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,47}$`)

// apnPattern accepts the RFC-aligned APN alphabet (labels of
// alphanumerics and hyphen, dot-separated), 3..100 octets.
var apnPattern = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]*[a-zA-Z0-9])?(\.[a-zA-Z0-9]([a-zA-Z0-9-]*[a-zA-Z0-9])?)*$`)

// IPType enumerates the bearer IP families.
type IPType string

const (
	IPv4   IPType = "ipv4"
	IPv6   IPType = "ipv6"
	IPv4v6 IPType = "ipv4v6"
)

func ValidIPType(t IPType) bool {
	switch t {
	case IPv4, IPv6, IPv4v6:
		return true
	}
	return false
}

// AuthMode enumerates the APN authentication modes. pap/chap require
// a password secret; DuckOS refuses secret-bearing argv, so only
// "none" is currently configurable.
type AuthMode string

const (
	AuthNone AuthMode = "none"
	AuthPAP  AuthMode = "pap"
	AuthCHAP AuthMode = "chap"
)

// Profile is one cellular connection profile.
type Profile struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	APN    string   `json:"apn"`
	IPType IPType   `json:"ipType"`
	Auth   AuthMode `json:"auth"`
	// UserRef / PassRef are canonical vault reference JSON strings.
	// They are admitted only together with pap/chap and are currently
	// gated unsupported at apply time (see package comment).
	UserRef string `json:"userRef,omitempty"`
	PassRef string `json:"passRef,omitempty"`
	// AllowRoaming permits registration on roaming networks.
	AllowRoaming bool `json:"allowRoaming"`
	// Metered marks the connection as volume-billed; consumers use it
	// for update scheduling and traffic policy.
	Metered bool `json:"metered"`
	// PreferredTechnology pins the RAT family: "" is automatic.
	PreferredTechnology string `json:"preferredTechnology,omitempty"`
	// Enabled profiles are reconciled at startup and retried on
	// failure.
	Enabled     bool   `json:"enabled"`
	Description string `json:"description,omitempty"`
}

// Valid enforces the per-profile contract.
func (p Profile) Valid() error {
	if !idPattern.MatchString(p.ID) {
		return errors.New("cellular: profile id is not canonical")
	}
	if p.Name == "" || len(p.Name) > MaxNameLen {
		return errors.New("cellular: profile name is empty or oversized")
	}
	if p.APN == "" || len(p.APN) > MaxAPNLen || !apnPattern.MatchString(p.APN) {
		return errors.New("cellular: apn is not canonical")
	}
	if !ValidIPType(p.IPType) {
		return errors.New("cellular: ipType is not canonical")
	}
	switch p.Auth {
	case AuthNone:
	case AuthPAP, AuthCHAP:
		if p.UserRef == "" || p.PassRef == "" {
			return errors.New("cellular: pap/chap require user and password vault references")
		}
		if len(p.UserRef) > 256 || len(p.PassRef) > 256 {
			return errors.New("cellular: credential reference is oversized")
		}
	default:
		return errors.New("cellular: auth mode is not canonical")
	}
	switch p.PreferredTechnology {
	case "", "3g", "4g", "5g":
	default:
		return errors.New("cellular: preferred technology is not canonical")
	}
	if len(p.Description) > 256 {
		return errors.New("cellular: description is oversized")
	}
	return nil
}

// Plan is the configured profile set. At most one profile is active
// at a time on the single modem; the plan carries the priority order.
type Plan struct {
	SchemaVersion string    `json:"schemaVersion"`
	Profiles      []Profile `json:"profiles"`
	// ActiveProfile is the profile the runtime should keep connected.
	ActiveProfile string `json:"activeProfile,omitempty"`
	GeneratedAt   int64  `json:"generated"`
}

// Valid enforces the plan contract.
func (p Plan) Valid() error {
	if p.SchemaVersion != SchemaVersion {
		return errors.New("cellular: schema version mismatch")
	}
	if len(p.Profiles) > MaxProfiles {
		return errors.New("cellular: too many profiles")
	}
	seen := map[string]bool{}
	for _, pr := range p.Profiles {
		if seen[pr.ID] {
			return errors.New("cellular: duplicate profile id")
		}
		seen[pr.ID] = true
		if err := pr.Valid(); err != nil {
			return err
		}
	}
	if p.ActiveProfile != "" && !seen[p.ActiveProfile] {
		return errors.New("cellular: active profile is not in the plan")
	}
	return nil
}

// Build sorts profiles by id and validates the plan.
func Build(profiles []Profile, active string, now time.Time) (Plan, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	sort.Slice(profiles, func(i, j int) bool { return profiles[i].ID < profiles[j].ID })
	plan := Plan{SchemaVersion: SchemaVersion, Profiles: profiles, ActiveProfile: active, GeneratedAt: now.Unix()}
	if err := plan.Valid(); err != nil {
		return Plan{}, err
	}
	return plan, nil
}

// Encode serialises the plan with the stable encoder.
func (p Plan) Encode() ([]byte, error) {
	if err := p.Valid(); err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(p); err != nil {
		return nil, err
	}
	if buf.Len() > MaxProfilesFile {
		return nil, errors.New("cellular: plan exceeds maximum serialised size")
	}
	return buf.Bytes(), nil
}

// Parse decodes a plan payload.
func Parse(data []byte) (Plan, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var p Plan
	if err := dec.Decode(&p); err != nil {
		return Plan{}, err
	}
	if dec.Decode(new(any)) != io.EOF {
		return Plan{}, errors.New("cellular: trailing data")
	}
	if err := p.Valid(); err != nil {
		return Plan{}, err
	}
	return p, nil
}

// SavePlan persists the plan atomically in dir.
func SavePlan(dir string, p Plan) error {
	if err := StateDir(dir); err != nil {
		return err
	}
	if _, err := LoadPlan(dir); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	data, err := p.Encode()
	if err != nil {
		return err
	}
	return atomicWritePlan(filepath.Join(dir, ProfilesFileName), data)
}

// LoadPlan reads the persisted plan. Missing → os.ErrNotExist;
// corrupt → ErrPlanCorrupt (never silently reset).
func LoadPlan(dir string) (Plan, error) {
	raw, err := privatefile.Read(filepath.Join(dir, ProfilesFileName), MaxProfilesFile)
	if err != nil {
		return Plan{}, err
	}
	if len(raw) > MaxProfilesFile {
		return Plan{}, fmt.Errorf("%w: file exceeds %d bytes", ErrPlanCorrupt, MaxProfilesFile)
	}
	p, err := Parse(raw)
	if err != nil {
		return Plan{}, fmt.Errorf("%w: %v", ErrPlanCorrupt, err)
	}
	return p, nil
}

// ProfilesFileName is the persisted plan file name.
const ProfilesFileName = "cellular-plan.json"

// ErrPlanCorrupt marks a present-but-invalid plan file.
var ErrPlanCorrupt = errors.New("cellular: persisted plan is corrupt")

// ConnectionState is the observed bearer lifecycle state.
type ConnectionState string

const (
	StateIdle          ConnectionState = "idle"
	StateRegistered    ConnectionState = "registered"
	StateConnecting    ConnectionState = "connecting"
	StateConnected     ConnectionState = "connected"
	StateDisconnecting ConnectionState = "disconnecting"
	StateFailed        ConnectionState = "failed"
)

// Status is the runtime view: one modem, the active profile, the
// registration and bearer evidence.
type Status struct {
	PlanEditable     bool            `json:"planEditable"`
	ControlAvailable bool            `json:"controlAvailable"`
	ControlReason    string          `json:"controlReason,omitempty"`
	SchemaVersion    string          `json:"schemaVersion"`
	Supported        bool            `json:"supported"`
	Reason           string          `json:"reason,omitempty"`
	Modem            ModemRef        `json:"modem,omitempty"`
	SIM              SIMState        `json:"sim,omitempty"`
	ActiveProfile    string          `json:"activeProfile,omitempty"`
	State            ConnectionState `json:"state,omitempty"`
	Operator         string          `json:"operator,omitempty"`
	Technology       string          `json:"technology,omitempty"`
	SignalPercent    int             `json:"signalPercent,omitempty"`
	Interface        string          `json:"interface,omitempty"`
	// Retry exposes the bounded reconnection policy state.
	RetryAttempt int    `json:"retryAttempt,omitempty"`
	NextRetryIn  string `json:"nextRetryIn,omitempty"`
	LastError    string `json:"lastError,omitempty"`
	ObservedAt   int64  `json:"observedAt"`
	// Bearer carries the actual committed bearer readback: the net
	// interface ModemManager created and the addressing it installed.
	// Empty when the modem is not connected.
	Bearer BearerReadback `json:"bearer,omitempty"`
	// Transaction carries the journal-first apply state; Desired is
	// the durably committed intent the reconciler converges to.
	Transaction   *TxState `json:"transaction,omitempty"`
	Desired       string   `json:"desired,omitempty"`
	ConfirmWindow int      `json:"confirmWindow,omitempty"`
}

// BearerReadback is the proof the connection actually carries
// traffic: interface, addresses, gateway and resolvers as installed
// by ModemManager. All fields are parsed from typed bearer output;
// nothing is guessed from the control port.
type BearerReadback struct {
	Connected bool     `json:"connected"`
	Interface string   `json:"interface,omitempty"`
	IPv4      []string `json:"ipv4,omitempty"`
	Gateway   string   `json:"gateway,omitempty"`
	DNS       []string `json:"dns,omitempty"`
}

// TxState is the bounded transaction view surfaced to the operator.
type TxState struct {
	ID    string `json:"id"`
	Phase string `json:"phase"`
}

// Intent is the durable connect/disconnect decision. It is the
// journal-first candidate document: committing an intent transaction
// is what makes the desired state survive restarts and govern the
// reconciler — the plan alone no longer implies "must be connected".
type Intent struct {
	SchemaVersion string `json:"schemaVersion"`
	// Desired is "connected" or "disconnected".
	Desired string `json:"desired"`
	// Profile names the plan profile to connect; empty selects the
	// active profile and is the only valid value for disconnected.
	Profile string `json:"profile,omitempty"`
}

const (
	IntentConnected    = "connected"
	IntentDisconnected = "disconnected"
)

// Valid enforces the intent contract.
func (i Intent) Valid() error {
	if i.SchemaVersion != SchemaVersion {
		return errors.New("cellular: intent schemaVersion is not canonical")
	}
	switch i.Desired {
	case IntentConnected:
	case IntentDisconnected:
		if i.Profile != "" {
			return errors.New("cellular: disconnect intent must not name a profile")
		}
	default:
		return errors.New("cellular: intent desired is not canonical")
	}
	if i.Profile != "" && !idPattern.MatchString(i.Profile) {
		return errors.New("cellular: intent profile is not canonical")
	}
	return nil
}

// EncodeIntent serialises an Intent with the stable encoder.
func EncodeIntent(i Intent) ([]byte, error) {
	return jsonMarshalStable(i)
}

// ParseIntent decodes a strict intent document.
func ParseIntent(data []byte) (Intent, error) {
	var i Intent
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&i); err != nil {
		return Intent{}, err
	}
	if dec.Decode(new(any)) != io.EOF {
		return Intent{}, errors.New("cellular: intent has trailing data")
	}
	if err := i.Valid(); err != nil {
		return Intent{}, err
	}
	return i, nil
}

// ModemRef identifies the modem the plan is bound to.
type ModemRef struct {
	Path         string `json:"path,omitempty"`
	Manufacturer string `json:"manufacturer,omitempty"`
	Model        string `json:"model,omitempty"`
}

// SIMState is the honest SIM report. Locked/PUK states carry the
// reason; DuckOS never attempts an unlock (see package comment).
type SIMState struct {
	Present bool   `json:"present"`
	State   string `json:"state,omitempty"`
	Reason  string `json:"reason,omitempty"`
}

func jsonMarshalStable(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func apnInSimpleConnect(apn string) string {
	return "apn=" + apn
}

func sanitizeReason(s string) string {
	if len(s) > 240 {
		s = s[:240]
	}
	return strings.TrimSpace(s)
}
