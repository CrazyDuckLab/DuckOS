package portal

import (
	"github.com/CrazyDuckLab/DuckOS/internal/nftlaunch"
	"strings"
	"testing"
	"time"
)

func validConfig() Config {
	return Config{
		SchemaVersion: SchemaVersion, Enabled: true,
		InterfaceID: "guest", InterfaceName: "duckguest0",
		PortalPort: 8080, SessionTTL: "4h", MaxSessions: 256,
		WalledGarden: []string{"192.0.2.0/24"},
	}
}

func TestConfigValidation(t *testing.T) {
	if err := validConfig().Validate(); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*Config){
		"bad-iface":  func(c *Config) { c.InterfaceName = "bad iface!" },
		"bad-port":   func(c *Config) { c.PortalPort = 0 },
		"bad-ttl":    func(c *Config) { c.SessionTTL = "10s" },
		"bad-max":    func(c *Config) { c.MaxSessions = 99999 },
		"bad-garden": func(c *Config) { c.WalledGarden = []string{"2001:db8::/64"} },
		"bad-schema": func(c *Config) { c.SchemaVersion = "9" },
	} {
		c := validConfig()
		mutate(&c)
		if err := c.Validate(); err == nil {
			t.Fatalf("%s must be refused", name)
		}
	}
}

func TestSessionLifecycle(t *testing.T) {
	s := NewSessions()
	now := time.Now()
	if _, err := s.Authorize("198.51.100.20", "aa:bb:cc:dd:ee:ff", now, time.Hour, 10); err != nil {
		t.Fatal(err)
	}
	if !s.IsAuthorized("198.51.100.20", now.Add(time.Minute)) {
		t.Fatal("session must be valid inside ttl")
	}
	if s.IsAuthorized("198.51.100.20", now.Add(2*time.Hour)) {
		t.Fatal("session must expire")
	}
	if _, err := s.Authorize("127.0.0.1", "", now, time.Hour, 10); err == nil {
		t.Fatal("loopback must be refused")
	}
	if _, err := s.Authorize("not-an-ip", "", now, time.Hour, 10); err == nil {
		t.Fatal("garbage must be refused")
	}
	// Bounds: a full table refuses new, distinct sessions; expired
	// entries are reclaimed by the next authorize.
	full := NewSessions()
	if _, err := full.Authorize("203.0.113.1", "", now, time.Hour, 2); err != nil {
		t.Fatal(err)
	}
	if _, err := full.Authorize("203.0.113.2", "", now, time.Hour, 2); err != nil {
		t.Fatal(err)
	}
	if _, err := full.Authorize("203.0.113.99", "", now, time.Hour, 2); err == nil {
		t.Fatal("full table must refuse new sessions")
	}
	later := now.Add(2 * time.Hour)
	if _, err := full.Authorize("203.0.113.99", "", later, time.Hour, 2); err != nil {
		t.Fatalf("expired entries must be reclaimed: %v", err)
	}
	if !full.IsAuthorized("203.0.113.99", later) || full.IsAuthorized("203.0.113.1", later) {
		t.Fatal("reclaim must keep only live sessions")
	}
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var out []byte
	for i > 0 {
		out = append([]byte{byte('0' + i%10)}, out...)
		i /= 10
	}
	return string(out)
}

func TestProgramDeterministicAndBounded(t *testing.T) {
	p1, err := Program(validConfig(), []string{"198.51.100.20", "198.51.100.10"})
	if err != nil {
		t.Fatal(err)
	}
	p2, err := Program(validConfig(), []string{"198.51.100.10", "198.51.100.20"})
	if err != nil {
		t.Fatal(err)
	}
	if p1 != p2 {
		t.Fatal("program must be deterministic regardless of input order")
	}
	for _, required := range []string{
		"destroy table inet duckos_portal",
		"set portal_auth",
		"ip saddr != @portal_auth tcp dport 80 redirect to :8080",
		"iifname != \"duckguest0\" return",
		"ip saddr @portal_auth accept",
		"ip daddr 192.0.2.0/24 accept",
	} {
		if !strings.Contains(p1, required) {
			t.Fatalf("missing %q in program:\n%s", required, p1)
		}
	}
	// Disabled portal is destroy-only: nothing intercepts traffic.
	off := validConfig()
	off.Enabled = false
	prog, err := Program(off, nil)
	if err != nil || strings.Contains(prog, "chain") {
		t.Fatalf("disabled portal must render destroy-only, got:\n%s (%v)", prog, err)
	}
	if _, err := Program(validConfig(), []string{"not-an-ip"}); err == nil {
		t.Fatal("garbage authorized address must be refused")
	}
}

func TestProgramSessionsCarriesKernelDeadlinesThroughLauncherGrammar(t *testing.T) {
	now := time.Now()
	sessions := []Session{{IP: "198.51.100.42", AuthorizedAt: now, ExpiresAt: now.Add(1500 * time.Millisecond)}}
	program, err := ProgramSessions(validConfig(), sessions, now)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(program, "198.51.100.42 timeout 1500ms") {
		t.Fatal("kernel deadline missing", program)
	}
	if strings.Contains(program, "ct state established,related accept") {
		t.Fatal("expired flow can bypass authorization")
	}
	if err = nftlaunch.ValidateBatch([]byte(program)); err != nil {
		t.Fatal("production launcher rejects timed session", err)
	}
	expired, err := ProgramSessions(validConfig(), sessions, now.Add(2*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(expired, "198.51.100.42") {
		t.Fatal("expired grant rendered")
	}
}

func TestProgramClientIsolationBlocksGuestToGuest(t *testing.T) {
	base := Config{SchemaVersion: SchemaVersion, Enabled: true, InterfaceID: "lan0", InterfaceName: "lan0", PortalPort: 8085, SessionTTL: "1h", MaxSessions: 8}
	now := time.Now()
	sessions := []Session{{IP: "10.60.0.2", AuthorizedAt: now, ExpiresAt: now.Add(time.Hour)}, {IP: "10.60.0.3", AuthorizedAt: now, ExpiresAt: now.Add(time.Hour)}}

	open, err := ProgramSessions(base, sessions, now)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(open, "@portal_auth ip daddr @portal_auth") {
		t.Fatal("isolation must be off by default")
	}

	iso := base
	iso.ClientIsolation = true
	program, err := ProgramSessions(iso, sessions, now)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(program, "ip saddr @portal_auth ip daddr @portal_auth counter drop") {
		t.Fatal("client isolation must emit the intra-guest drop before the accept")
	}
	// The walled garden and the final drop stay in place.
	if !strings.Contains(program, "counter drop") {
		t.Fatal("the fail-closed tail must remain")
	}
	// Disabled portal still destroys the table regardless of isolation.
	off := iso
	off.Enabled = false
	program, err = ProgramSessions(off, sessions, now)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(program, "destroy table inet duckos_portal") {
		t.Fatal("disabled portal must destroy the table")
	}
}
