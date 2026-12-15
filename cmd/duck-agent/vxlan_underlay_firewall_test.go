package main

import (
	"strings"
	"testing"

	"github.com/CrazyDuckLab/DuckOS/internal/vxlan"
)

func TestVxlanUnderlayInsertShape(t *testing.T) {
	cfg := vxlan.Config{SchemaVersion: 1, Links: []vxlan.VxlanLink{
		{Name: "vxlan10", VNI: 10, Local: "198.51.100.20", Remote: "198.51.100.21", Dev: "eth1", MTU: 1450},
		{Name: "vxlan20", VNI: 20, Local: "198.51.100.20", Remote: "198.51.100.21", Dev: "eth1", DstPort: 8472, MTU: 1450},
	}}
	b := buildUnderlayInserts(cfg)
	lines := splitLines(b)
	if len(lines) != 2 {
		t.Fatalf("expected 2 inserts, got %d:\n%s", len(lines), b)
	}
	for i, want := range []string{
		`add rule inet duckos input iifname "eth1" udp dport 4789 counter accept comment "vxlan underlay vxlan10"`,
		`add rule inet duckos input iifname "eth1" udp dport 8472 counter accept comment "vxlan underlay vxlan20"`,
	} {
		if lines[i] != want {
			t.Fatalf("insert %d mismatch:\n got: %s\nwant: %s", i, lines[i], want)
		}
	}
}

func splitLines(s string) []string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if strings.TrimSpace(l) != "" {
			out = append(out, l)
		}
	}
	return out
}
