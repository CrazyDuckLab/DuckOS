package frr

import (
	"encoding/json"
	"strings"
	"testing"
)

// P034 "Route Filters / Redistribution": route-map stanzas are part of
// the canonical config. The render must emit deterministic
// (name, seq)-sorted stanzas with the match/set clauses; Valid refuses
// non-canonical names, bad actions, out-of-range seq and unsafe
// clauses. The independent witness: outputs/codex-handoff-876b4bb
// /REPORT.md finding 6 — the P034 editor once sent route.map through
// the config compose (refused) with a static-route form (wrong type).
func TestRenderRouteMapsDeterministic(t *testing.T) {
	c := Config{
		Daemons: []Daemon{"zebra", "bgpd"},
		RouteMaps: []RouteMap{
			{Name: "export-edge", Action: "permit", Seq: 20, MatchPrefixList: "lan-out", Set: "localpref 200"},
			{Name: "export-edge", Action: "deny", Seq: 10, MatchPrefixList: "priv-out"},
			{Name: "import-edge", Action: "permit", Seq: 30, MatchPrefixList: "wan-in"},
		},
	}
	out, err := Render(c)
	if err != nil {
		t.Fatal(err)
	}
	lines := []string{}
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, "route-map") || strings.HasPrefix(l, " match") || strings.HasPrefix(l, " set") {
			lines = append(lines, l)
		}
	}
	want := []string{
		"route-map export-edge deny 10",
		" match ip address prefix-list priv-out",
		"route-map export-edge permit 20",
		" match ip address prefix-list lan-out",
		" set localpref 200",
		"route-map import-edge permit 30",
		" match ip address prefix-list wan-in",
	}
	if strings.Join(lines, "\n") != strings.Join(want, "\n") {
		t.Fatalf("route-map render mismatch:\n got: %s\nwant: %s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
}

func TestRouteMapValidRefusals(t *testing.T) {
	cases := []RouteMap{
		{Name: "bad name", Action: "permit", Seq: 10, MatchPrefixList: "x"},
		{Name: "ok", Action: "forward", Seq: 10, MatchPrefixList: "x"},
		{Name: "ok", Action: "permit", Seq: 0, MatchPrefixList: "x"},
		{Name: "ok", Action: "permit", Seq: 70000, MatchPrefixList: "x"},
		{Name: "ok", Action: "permit", Seq: 10, MatchPrefixList: "x\nroute-map injected"},
		{Name: "ok", Action: "permit", Seq: 10, MatchPrefixList: "x", Set: "localpref 1 # comment"},
	}
	for i, rm := range cases {
		if err := rm.Valid(); err == nil {
			t.Fatalf("case %d accepted invalid route-map: %+v", i, rm)
		}
	}
	good := RouteMap{Name: "ok", Action: "permit", Seq: 10, MatchPrefixList: "x", Set: "localpref 150"}
	if err := good.Valid(); err != nil {
		t.Fatalf("valid route-map refused: %v", err)
	}
}

// The typed config decodes routeMaps from the candidate JSON (the
// editor's apply body) — DisallowUnknownFields-style strictness must
// keep accepting the new section.
func TestConfigJSONRoundTripRouteMaps(t *testing.T) {
	raw := `{"daemons":["zebra","bgpd"],"routeMaps":[{"name":"export-edge","action":"permit","seq":10,"matchPrefixList":"lan-out","set":"localpref 150"}]}`
	var c Config
	if err := json.Unmarshal([]byte(raw), &c); err != nil {
		t.Fatal(err)
	}
	if len(c.RouteMaps) != 1 || c.RouteMaps[0].Name != "export-edge" || c.RouteMaps[0].Seq != 10 {
		t.Fatalf("routeMaps decode mismatch: %+v", c.RouteMaps)
	}
	if err := c.Valid(); err != nil {
		t.Fatalf("config with routeMaps invalid: %v", err)
	}
}
