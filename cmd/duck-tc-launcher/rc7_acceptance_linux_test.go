//go:build linux

package main

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/CrazyDuckLab/DuckOS/internal/tclaunch"
)

// RC7 kernel witness, restored from the rc7 witness lineage (fd4e4956):
// against real kernel state inside an explicitly requested disposable
// rootless network namespace, the scoped tc launcher must REFUSE to
// replace a foreign root qdisc — and the kernel must prove the
// foreign qdisc 77: survived.
func TestRC7TCForeignQdiscKernelWitness(t *testing.T) {
	host := os.Getenv("TASK_HOST_NETNS")
	self, err := os.Readlink("/proc/self/ns/net")
	if err != nil || host == "" || self == host || os.Getenv("DUCKOS_RC7_WITNESS") != "1" {
		t.Skip("requires explicit disposable rootless network namespace")
	}
	for _, args := range [][]string{{"link", "add", "rc7tc", "type", "dummy"}, {"link", "set", "rc7tc", "up"}} {
		if out, err := exec.Command("ip", args...).CombinedOutput(); err != nil {
			t.Fatalf("fixture: %s %v", out, err)
		}
	}
	t.Cleanup(func() { _ = exec.Command("ip", "link", "del", "rc7tc").Run() })
	if out, err := exec.Command("tc", "qdisc", "add", "dev", "rc7tc", "root", "handle", "77:", "fq_codel").CombinedOutput(); err != nil {
		t.Fatalf("fixture: %s %v", out, err)
	}
	s := tclaunch.NewServer(tclaunch.ServerConfig{TCBinary: "/usr/sbin/tc"})
	resp := s.ServeRequest(context.Background(), tclaunch.Request{Op: tclaunch.OpMutate, Args: []string{"qdisc", "replace", "dev", "rc7tc", "root", "handle", "100:", "fq_codel"}})
	out, err := exec.Command("tc", "qdisc", "show", "dev", "rc7tc").CombinedOutput()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "77:") {
		t.Fatalf("REPRODUCED: launcher replaced a FOREIGN root qdisc: %s (response %+v)", out, resp)
	}
	if resp.OK {
		t.Fatalf("foreign mutation must be refused: %+v", resp)
	}
}
