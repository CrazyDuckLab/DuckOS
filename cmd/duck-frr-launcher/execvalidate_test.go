//go:build linux

package main

import (
	"strings"
	"testing"
)

// TestValidateExecArgs pins the launcher-side EXEC contract: the
// allowlisted daemons, the canonical pathspace, path containment
// under /run/frr/<pathspace>/, and the exact passthrough shapes.
// This is the in-code half of the ADR-0002 rule that the privileged
// contract never accepts a caller-selected executable or
// unrestricted file paths.
func TestValidateExecArgs(t *testing.T) {
	ps := "ps-a"
	base := "/run/frr/" + ps
	good := []string{"bgpd", ps, base + "/frr.conf", base + "/bgpd.log", base + "/bgpd.pid", "-i", base + "/bgpd.pid"}
	b, p, conf, logPath, pidFile, pass, err := validateExecArgs(good)
	if err != nil {
		t.Fatalf("good args rejected: %v", err)
	}
	if b != "bgpd" || p != ps || conf != base+"/frr.conf" || logPath != base+"/bgpd.log" || pidFile != base+"/bgpd.pid" || len(pass) != 2 {
		t.Fatalf("good args parsed wrong: %q %q %q %q %q %v", b, p, conf, logPath, pidFile, pass)
	}

	for name, args := range map[string][]string{
		"path-traversal-binary": {"../../bin/sh", ps, base + "/frr.conf", base + "/z.log", base + "/zebra.pid"},
		"unknown-binary":        {"watchfrr", ps, base + "/frr.conf", base + "/z.log", base + "/zebra.pid"},
		"binary-with-dot":       {"zebra2", ps, base + "/frr.conf", base + "/z.log", base + "/zebra2.pid"},
		"bad-pathspace":         {"zebra", "../evil", base + "/frr.conf", base + "/z.log", base + "/zebra.pid"},
		"pathspace-traversal":   {"zebra", "ps/../../etc", "/etc/frr/frr.conf", base + "/z.log", base + "/zebra.pid"},
		"conf-escape":           {"zebra", ps, "/etc/shadow", base + "/z.log", base + "/zebra.pid"},
		"log-escape":            {"zebra", ps, base + "/frr.conf", "/tmp/x.log", base + "/zebra.pid"},
		"pid-escape":            {"zebra", ps, base + "/frr.conf", base + "/z.log", "/run/duckos-agent/zebra.pid"},
		"pid-name-mismatch":     {"zebra", ps, base + "/frr.conf", base + "/z.log", base + "/bgpd.pid"},
		"conf-wrong-suffix":     {"zebra", ps, base + "/frr.txt", base + "/z.log", base + "/zebra.pid"},
		"argv-smuggle":          {"zebra", ps, base + "/frr.conf", base + "/z.log", base + "/zebra.pid", "-S"},
		"argv-unknown-flag":     {"zebra", ps, base + "/frr.conf", base + "/z.log", base + "/zebra.pid", "--skip_runas"},
		"too-few-args":          {"zebra", ps, base + "/frr.conf"},
	} {
		if _, _, _, _, _, _, err := validateExecArgs(args); err == nil {
			t.Fatalf("%s: must be rejected", name)
		}
	}

	// The two argv shapes the agent actually sends are accepted.
	for _, pass := range [][]string{
		{"-s", "90000000", "-i", base + "/zebra.pid"},
		{"-i", base + "/zebra.pid"},
		{},
	} {
		args := append([]string{"zebra", ps, base + "/frr.conf", base + "/zebra.log", base + "/zebra.pid"}, pass...)
		if _, _, _, _, _, _, err := validateExecArgs(args); err != nil {
			t.Fatalf("zebra argv %v rejected: %v", pass, err)
		}
	}
	if !strings.Contains(base, "/run/frr/") {
		t.Fatal("sanity")
	}
}
