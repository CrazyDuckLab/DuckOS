//go:build linux

// Command duck-tc-launcher is the scoped privileged tc launcher: a
// root-side daemon with exactly CAP_NET_ADMIN that executes the
// allow-listed tc(8) operations the QoS runner needs on behalf of
// the zero-capability Agent over a SO_PEERCRED-gated Unix socket.
package main

import (
	"context"
	"flag"
	"log"
	"os"
	"strings"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/tclaunch"
)

func main() {
	listen := flag.String("listen", tclaunch.DefaultSocket, "unix socket to serve")
	tcBin := flag.String("tc", "/usr/sbin/tc", "fixed tc(8) binary path")
	agentUID := flag.Int("agent-uid", 0, "the only peer uid accepted (0 = this process uid)")
	flag.Parse()
	if *agentUID == 0 {
		*agentUID = os.Getuid()
	}
	srv := tclaunch.NewServer(tclaunch.ServerConfig{TCBinary: *tcBin, AgentUID: *agentUID})
	if err := srv.Listen(*listen); err != nil {
		log.Fatalf("duck-tc-launcher: %v", err)
	}
	log.Printf("duck-tc-launcher: serving scoped traffic shaping on %s", *listen)
	if err := srv.Serve(); err != nil {
		log.Fatalf("duck-tc-launcher: %v", err)
	}
	_ = context.Background
	_ = time.Second
	_ = strings.TrimSpace
}
