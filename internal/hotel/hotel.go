// Package hotel owns the Hotel Mode preset: a thin, typed layer that
// composes the captive portal, the guest LAN intent and a bandwidth
// class into a room profile. Hotel Mode owns NO firewall, DHCP or
// shaping implementation of its own — every profile resolves into the
// intents of the existing subsystems, applied through their existing
// surfaces.
package hotel

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/portal"
)

const SchemaVersion = "1"

// MaxRooms bounds the room table.
const MaxRooms = 512

var roomID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

// Room is one guest room / short-lived network profile.
type Room struct {
	ID          string `json:"id"`
	Label       string `json:"label,omitempty"`
	InterfaceID string `json:"interfaceId"` // guest LAN/VLAN interface id
	Portal      bool   `json:"portal"`      // bind the captive portal
	SessionTTL  string `json:"sessionTtl"`  // guest session lifetime
	AccessCode  string `json:"accessCode,omitempty"`
	// CheckedInAt is the unix second the access code was issued; a
	// zero value means the room is configured but not occupied.
	CheckedInAt int64 `json:"checkedInAt,omitempty"`
	// BandwidthClass names a QoS class the room's traffic maps to.
	// Empty leaves traffic unclassified.
	BandwidthClass string `json:"bandwidthClass,omitempty"`
	// ClientIsolation requests guest-to-guest blocking for this
	// room's sessions. When IsolationExplicit is false the live
	// portal policy is inherited instead (the hotel composition must
	// never silently downgrade isolation).
	ClientIsolation   bool      `json:"clientIsolation,omitempty"`
	IsolationExplicit bool      `json:"isolationExplicit,omitempty"`
	ExpiresAt         time.Time `json:"expiresAt"` // room checkout; zero = no expiry
	Notes             string    `json:"notes,omitempty"`
}

// Plan is the resolved composition of a room into the underlying
// subsystem intents.
type Plan struct {
	Room         Room          `json:"room"`
	PortalConfig portal.Config `json:"portalConfig"`
}

// Model is the room table.
type Model struct {
	SchemaVersion string `json:"schemaVersion"`
	Rooms         []Room `json:"rooms"`
}

func (r Room) Valid(now time.Time) error {
	if !roomID.MatchString(r.ID) {
		return errors.New("hotel: room id is not canonical")
	}
	if len(r.Label) > 64 || len(r.Notes) > 256 {
		return errors.New("hotel: label or notes exceed bounds")
	}
	if r.InterfaceID == "" {
		return errors.New("hotel: room requires a guest interface")
	}
	if r.SessionTTL != "" {
		ttl, err := time.ParseDuration(r.SessionTTL)
		if err != nil || ttl < time.Minute || ttl > 24*time.Hour {
			return errors.New("hotel: session ttl must be between 1m and 24h")
		}
	}
	if !r.ExpiresAt.IsZero() && !now.Before(r.ExpiresAt) {
		return errors.New("hotel: room has already expired")
	}
	return nil
}

// Compose resolves a room into the portal intent. The LAN, DHCP and
// QoS intents already exist per interface; the plan only carries what
// Hotel Mode adds on top of them.
func (r Room) Compose(interfaceName string, portalPort int) (Plan, error) {
	now := time.Now()
	if err := r.Valid(now); err != nil {
		return Plan{}, err
	}
	ttl := r.SessionTTL
	if ttl == "" {
		ttl = "4h"
	}
	plan := Plan{Room: r}
	if r.Portal {
		plan.PortalConfig = portal.Config{
			SchemaVersion: portal.SchemaVersion,
			Enabled:       true,
			InterfaceID:   r.InterfaceID,
			InterfaceName: interfaceName,
			PortalPort:    portalPort,
			SessionTTL:    ttl,
			MaxSessions:   portal.MaxSessions,
		}
		plan.PortalConfig.ClientIsolation = r.ClientIsolation
		if err := plan.PortalConfig.Validate(); err != nil {
			return Plan{}, fmt.Errorf("hotel: composed portal intent invalid: %w", err)
		}
	}
	return plan, nil
}

// Expired reports rooms past checkout at the given time.
func Expired(m Model, now time.Time) []string {
	out := []string{}
	for _, r := range m.Rooms {
		if !r.ExpiresAt.IsZero() && !now.Before(r.ExpiresAt) {
			out = append(out, r.ID)
		}
	}
	sort.Strings(out)
	return out
}

// ValidateModel enforces table-wide invariants: bounded size, unique
// ids, every room valid.
func ValidateModel(m Model, now time.Time) error {
	if m.SchemaVersion != SchemaVersion {
		return errors.New("hotel: unsupported schema version")
	}
	if len(m.Rooms) > MaxRooms {
		return errors.New("hotel: room table exceeds limit")
	}
	seen := map[string]bool{}
	for _, r := range m.Rooms {
		if err := r.Valid(now); err != nil {
			return fmt.Errorf("hotel: room %s: %w", r.ID, err)
		}
		if seen[r.ID] {
			return errors.New("hotel: duplicate room id")
		}
		seen[r.ID] = true
	}
	return nil
}
