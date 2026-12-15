//go:build linux

// Command duck-route-launcher is the scoped privileged route
// launcher: a root-side daemon with exactly CAP_NET_ADMIN that
// programs DuckOS-owned private policy tables and rules on behalf of
// the zero-capability Agent over a SO_PEERCRED-gated Unix socket.
//
// The operation set is closed (see internal/routelaunch): route
// show/replace/del inside tables 10000-10999 and rule add/del in the
// priority band 20000-21998 targeting those tables. The main table is
// unreachable by construction.
package main

import (
	"flag"
	"log"
	"os"

	"github.com/CrazyDuckLab/DuckOS/internal/routelaunch"
)

func main() {
	listen := flag.String("listen", routelaunch.DefaultSocket, "unix socket to serve")
	ipBin := flag.String("ip", "/usr/sbin/ip", "fixed ip(8) binary path")
	agentUID := flag.Int("agent-uid", 0, "the only peer uid accepted (0 = this process uid)")
	flag.Parse()
	if *agentUID == 0 {
		*agentUID = os.Getuid()
	}
	srv := &routelaunch.Server{IPBinary: *ipBin, AgentUID: *agentUID}
	if err := srv.Listen(*listen); err != nil {
		log.Fatalf("duck-route-launcher: %v", err)
	}
	log.Printf("duck-route-launcher: serving scoped policy routing on %s", *listen)
	if err := srv.Serve(); err != nil {
		log.Fatalf("duck-route-launcher: %v", err)
	}
}
