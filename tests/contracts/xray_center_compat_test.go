package contracts

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/CrazyDuckLab/DuckOS/internal/xray"
)

// The beta.4 Xray Center (develop/xray-center) is under separate
// development and is NOT merged into beta.5. These tests pin the
// beta.5 surfaces the future integration will build on, so a change
// here is a deliberate, visible contract break rather than a silent
// one. The contracts are:
//
// C1: the xray catalog surface (servers/users/profiles/subscriptions
//     CRUD + runtime re-apply) keeps its typed model — the center's
//     nodes/rotation flow drives this surface, not a duplicate DB.
// C2: the outbound subscription payload (BuildSubscriptionURL /
//     DecodeSubscriptionURL) round-trips — the center's import/export
//     and the public subscription endpoint depend on it.
// C3: no second user database: the center integrates through the
//     existing catalog/vault, so beta.5 must keep secret material as
//     vault references (verified by the server-level tests in
//     internal/xray; this file only pins the payload contract).

func TestXrayCenterContractSubscriptionPayloadRoundTrip(t *testing.T) {
	servers := []xray.Server{contractServerFixture()}
	users := []xray.User{contractUserFixture(servers[0].ID)}
	payload, err := xray.BuildSubscriptionURL(servers, users)
	if err != nil {
		t.Fatalf("subscription payload build failed: %v", err)
	}
	if payload.URL == "" {
		t.Fatal("subscription payload must not be empty")
	}
	lines, err := xray.DecodeSubscriptionURL(payload.URL)
	if err != nil {
		t.Fatalf("subscription payload decode failed: %v", err)
	}
	if len(lines) != 1 || !strings.HasPrefix(lines[0], "vless://") {
		t.Fatalf("round trip lost the share link: %q", lines)
	}
}

func TestXrayCenterContractRenderConfigIsDeterministic(t *testing.T) {
	servers := []xray.Server{{
		ID:        strings.Repeat("ab", 16),
		Name:      "edge-1",
		Protocol:  "vless",
		Transport: "tcp",
		Security:  "none",
		Listen:    "203.0.113.10:443",
		Port:      443,
		Enabled:   true,
	}}
	users := []xray.User{{ID: "u-1", ServerID: strings.Repeat("ab", 16), UUID: "5e1f0b1e-6f2a-4c1e-9a3b-0f7d1c2b3a4c", Email: "client-1@duckos.local", Enabled: true}}
	cfg1, err1 := xray.RenderConfig(servers, users, nil, nil)
	cfg2, err2 := xray.RenderConfig(servers, users, nil, nil)
	if err1 != nil || err2 != nil {
		t.Fatalf("render failed: %v %v", err1, err2)
	}
	raw1, jerr1 := json.Marshal(cfg1)
	raw2, jerr2 := json.Marshal(cfg2)
	if jerr1 != nil || jerr2 != nil {
		t.Fatalf("config marshal failed: %v %v", jerr1, jerr2)
	}
	if string(raw1) != string(raw2) {
		t.Fatal("config render must be deterministic — the center's staged rotation replays it")
	}
}

// contractServerFixture mirrors the production xray fixtures: a
// plain VLESS+TCP server on a fixed loopback address. The contract
// tests are payload-shape tests, not runtime tests, so no port is
// reserved and nothing binds.
func contractServerFixture() xray.Server {
	return xray.Server{
		ID:        "0123456789abcdef0123456789abcdef",
		Name:      "primary",
		Protocol:  xray.ProtocolVLESS,
		Transport: xray.TransportTCP,
		Security:  xray.SecurityNone,
		Listen:    "127.0.0.1:443",
		Port:      443,
		Enabled:   true,
	}
}

func contractUserFixture(serverID string) xray.User {
	return xray.User{
		ID:       "fedcba9876543210fedcba9876543210",
		ServerID: serverID,
		Name:     "alice",
		UUID:     "deadbeef-dead-beef-dead-beefdeadbeef",
		Email:    "alice@example.invalid",
		Enabled:  true,
		Credential: &xray.KeyRef{
			VaultID:  "0123456789abcdef0123456789abcdef",
			Revision: "0123456789abcdef0123456789abcdef",
			KeyID:    "0123456789abcdef0123456789abcdef",
		},
	}
}
