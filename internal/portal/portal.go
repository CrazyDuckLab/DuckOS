// Package portal owns the optional captive portal subsystem: the
// guest session model, the walled-garden nftables program and the
// persistence contract. The portal never intercepts traffic on a
// network unless it is explicitly enabled for that network's
// interface.
package portal

import (
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const SchemaVersion = "1"

// MaxSessions bounds the session table; a captive portal on a /24
// LAN cannot legitimately exceed a few hundred concurrent guests.
const MaxSessions = 1024

// MaxWalledGarden bounds the pre-auth allowlist.
const MaxWalledGarden = 32

var ifacePattern = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_.-]{0,14}$`)

// Config is the portal intent. InterfaceName is the kernel interface
// the portal polices (the guest LAN bridge); PortalPort is where
// redirected HTTP lands (the portal page listener); WalledGarden
// lists destination CIDRs reachable without a session.
type Config struct {
	SchemaVersion string   `json:"schemaVersion"`
	Enabled       bool     `json:"enabled"`
	InterfaceID   string   `json:"interfaceId"`
	InterfaceName string   `json:"interfaceName"`
	PortalPort    int      `json:"portalPort"`
	SessionTTL    string   `json:"sessionTtl"`
	MaxSessions   int      `json:"maxSessions"`
	WalledGarden  []string `json:"walledGarden,omitempty"`
	// ClientIsolation blocks authorized guests from reaching each
	// other through the portal forward chain (hotel-room style
	// isolation). The management plane is unaffected: it never
	// traverses the guest forward path.
	ClientIsolation bool `json:"clientIsolation,omitempty"`
}

// Session is one authorized guest.
type Session struct {
	IP           string    `json:"ip"`
	MAC          string    `json:"mac,omitempty"`
	AuthorizedAt time.Time `json:"authorizedAt"`
	ExpiresAt    time.Time `json:"expiresAt"`
}

// Store is the persisted portal state document.
type Store struct {
	SchemaVersion string    `json:"schemaVersion"`
	Sessions      []Session `json:"sessions"`
}

func (c Config) Validate() error {
	if c.SchemaVersion != SchemaVersion {
		return errors.New("portal: unsupported schema version")
	}
	if !ifacePattern.MatchString(c.InterfaceName) {
		return errors.New("portal: interface name is not canonical")
	}
	if c.PortalPort < 1 || c.PortalPort > 65535 {
		return errors.New("portal: portal port out of range")
	}
	ttl, err := time.ParseDuration(c.SessionTTL)
	if err != nil || ttl < time.Minute || ttl > 24*time.Hour {
		return errors.New("portal: session ttl must be between 1m and 24h")
	}
	if c.MaxSessions < 1 || c.MaxSessions > MaxSessions {
		return errors.New("portal: max sessions out of range")
	}
	if len(c.WalledGarden) > MaxWalledGarden {
		return errors.New("portal: walled garden exceeds limit")
	}
	for _, cidr := range c.WalledGarden {
		p, err := netip.ParsePrefix(cidr)
		if err != nil || p != p.Masked() || !p.Addr().Is4() {
			return errors.New("portal: walled garden entry must be a masked IPv4 CIDR")
		}
	}
	return nil
}

// TTL parses the configured session lifetime.
func (c Config) TTL() (time.Duration, error) {
	return time.ParseDuration(c.SessionTTL)
}

// Sessions is the in-memory session table. All mutations are
// goroutine-safe; expiry is enforced on every read and sweep.
type Sessions struct {
	mu       sync.Mutex
	sessions map[string]Session
}

func NewSessions() *Sessions {
	return &Sessions{sessions: map[string]Session{}}
}

// Authorize grants ip a session for ttl. When the table is full the
// oldest expired entry is reclaimed; a still-valid full table
// refuses new sessions.
func (s *Sessions) Authorize(ip, mac string, now time.Time, ttl time.Duration, max int) (Session, error) {
	addr, err := netip.ParseAddr(ip)
	if err != nil || !addr.Is4() || addr.IsLoopback() || addr.IsMulticast() || addr.IsUnspecified() {
		return Session{}, errors.New("portal: session address must be a usable unicast IPv4")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expireLocked(now)
	if _, ok := s.sessions[ip]; !ok && len(s.sessions) >= max {
		return Session{}, errors.New("portal: session table is full")
	}
	sess := Session{IP: ip, MAC: mac, AuthorizedAt: now, ExpiresAt: now.Add(ttl)}
	s.sessions[ip] = sess
	return sess, nil
}

func (s *Sessions) Revoke(ip string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.sessions[ip]
	delete(s.sessions, ip)
	return ok
}

func (s *Sessions) IsAuthorized(ip string, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expireLocked(now)
	sess, ok := s.sessions[ip]
	return ok && now.Before(sess.ExpiresAt)
}

// AuthorizedIPs returns the currently valid addresses, sorted for
// deterministic nft rendering.
func (s *Sessions) AuthorizedIPs(now time.Time) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expireLocked(now)
	out := make([]string, 0, len(s.sessions))
	for ip := range s.sessions {
		out = append(out, ip)
	}
	sort.Strings(out)
	return out
}

// Snapshot returns the currently valid sessions sorted by IP.
func (s *Sessions) Snapshot(now time.Time) []Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expireLocked(now)
	out := make([]Session, 0, len(s.sessions))
	for _, sess := range s.sessions {
		out = append(out, sess)
	}
	sort.Slice(out, func(i, j int) bool { return ipLess(out[i].IP, out[j].IP) })
	return out
}

func ipLess(a, b string) bool {
	na, err1 := netip.ParseAddr(a)
	nb, err2 := netip.ParseAddr(b)
	if err1 != nil || err2 != nil {
		return a < b
	}
	return na.Compare(nb) < 0
}

// Sweep prunes expired entries and reports how many remained.
func (s *Sessions) Sweep(now time.Time) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expireLocked(now)
	return len(s.sessions)
}

func (s *Sessions) expireLocked(now time.Time) {
	for ip, sess := range s.sessions {
		if !now.Before(sess.ExpiresAt) {
			delete(s.sessions, ip)
		}
	}
}

// Program renders the portal's nftables table for the inet duckos_portal
// owned table. The program is a complete atomic replacement:
//
//   - nat prerouting: unauthenticated HTTP from the guest LAN is
//     redirected to the portal page.
//   - filter forward (ahead of the router's policy-drop chain):
//     authorized sources pass; established flows pass; the router's
//     own DNS (input path) is untouched; walled-garden destinations
//     pass; everything else from the guest LAN drops.
//
// A disabled portal renders a destroy-only program.
func Program(c Config, authorized []string) (string, error) {
	if err := c.Validate(); err != nil {
		return "", err
	}
	if !c.Enabled {
		return "destroy table inet duckos_portal\n", nil
	}
	// Deterministic rendering: the set literal is sorted regardless of
	// caller order.
	authorized = append([]string(nil), authorized...)
	sort.Strings(authorized)
	for _, ip := range authorized {
		addr, err := netip.ParseAddr(ip)
		if err != nil || !addr.Is4() {
			return "", fmt.Errorf("portal: authorized address %q is not IPv4", ip)
		}
	}
	var b strings.Builder
	b.WriteString("destroy table inet duckos_portal\ntable inet duckos_portal {\n")
	b.WriteString(" set portal_auth {\n  type ipv4_addr\n  flags interval\n")
	if len(authorized) > 0 {
		fmt.Fprintf(&b, "  elements = { %s }\n", strings.Join(authorized, ", "))
	}
	b.WriteString(" }\n")
	fmt.Fprintf(&b, " chain portal_pre {\n  type nat hook prerouting priority dstnat; policy accept;\n")
	fmt.Fprintf(&b, "  iifname %q ip saddr != @portal_auth tcp dport 80 redirect to :%d\n", c.InterfaceName, c.PortalPort)
	b.WriteString(" }\n")
	fmt.Fprintf(&b, " chain portal_fwd {\n  type filter hook forward priority -10; policy accept;\n")
	fmt.Fprintf(&b, "  iifname != %q return\n", c.InterfaceName)
	if c.ClientIsolation {
		// Guest-to-guest traffic dies before the authorization
		// accept: isolation is a property of the client set, not of
		// individual sessions.
		b.WriteString("  ip saddr @portal_auth ip daddr @portal_auth counter drop\n")
	}
	b.WriteString("  ip saddr @portal_auth accept\n")

	for _, cidr := range c.WalledGarden {
		fmt.Fprintf(&b, "  ip daddr %s accept\n", cidr)
	}
	b.WriteString("  drop\n")
	b.WriteString(" }\n}\n")
	return b.String(), nil
}

// ProgramSessions places absolute session expiry in the kernel. An Agent
// restart or a quiet portal must not prolong a previously granted session.
func ProgramSessions(c Config, sessions []Session, now time.Time) (string, error) {
	sessions = append([]Session(nil), sessions...)
	sort.Slice(sessions, func(i, j int) bool { return ipLess(sessions[i].IP, sessions[j].IP) })
	ips := []string{}
	elements := []string{}
	for _, session := range sessions {
		ms := session.ExpiresAt.Sub(now).Milliseconds()
		if ms <= 0 {
			continue
		}
		if ms > int64((24*time.Hour)/time.Millisecond) {
			return "", errors.New("portal: session deadline exceeds limit")
		}
		ips = append(ips, session.IP)
		elements = append(elements, fmt.Sprintf("%s timeout %dms", session.IP, ms))
	}
	program, err := Program(c, ips)
	if err != nil || !c.Enabled {
		return program, err
	}
	program = strings.Replace(program, "flags interval", "flags interval,timeout", 1)
	if len(ips) > 0 {
		program = strings.Replace(program, "elements = { "+strings.Join(ips, ", ")+" }", "elements = { "+strings.Join(elements, ", ")+" }", 1)
	}
	return program, nil
}
