//go:build linux

package main

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/routelaunch"
)

// RC7 kernel witness, restored from the rc7 witness lineage (fd4e4956):
// against real kernel state inside an explicitly requested disposable
// rootless network namespace, a scoped route launcher must REFUSE a
// request that would mutate the main table — and the kernel must prove
// the refusal (no rc7route route appears in table main).
func TestRC7RouteMainTableKernelWitness(t *testing.T) {
	host := os.Getenv("TASK_HOST_NETNS")
	self, err := os.Readlink("/proc/self/ns/net")
	if err != nil || host == "" || self == host || os.Getenv("DUCKOS_RC7_WITNESS") != "1" {
		t.Skip("requires explicit disposable rootless network namespace")
	}
	if out, err := exec.Command("ip", "link", "add", "rc7route", "type", "dummy").CombinedOutput(); err != nil {
		t.Fatalf("fixture: %s %v", out, err)
	}
	t.Cleanup(func() { _ = exec.Command("ip", "link", "del", "rc7route").Run() })
	if out, err := exec.Command("ip", "link", "set", "rc7route", "up").CombinedOutput(); err != nil {
		t.Fatalf("fixture: %s %v", out, err)
	}
	s := &routelaunch.Server{IPBinary: "/usr/sbin/ip", ExecTimeout: 15 * time.Second}
	resp := s.ServeRequest(context.Background(), routelaunch.Request{Op: routelaunch.OpRouteRepl, Table: 10100, Args: []string{"203.0.113.0/24", "dev", "rc7route", "table", "main"}})
	t.Logf("launcher response: %+v", resp)
	out, err := exec.Command("ip", "route", "show", "table", "main", "203.0.113.0/24").CombinedOutput()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "rc7route") {
		t.Fatalf("REPRODUCED: scoped launcher mutated MAIN table: %s (response %+v)", out, resp)
	}
	if resp.OK {
		t.Fatalf("unscoped request should be refused: %+v", resp)
	}
}
