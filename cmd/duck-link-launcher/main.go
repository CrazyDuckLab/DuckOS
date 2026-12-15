//go:build linux

// Command duck-link-launcher is the scoped privileged bridge-port
// launcher: a root-side daemon with exactly CAP_NET_ADMIN that
// applies port-security state (locked / mab / learning / flood /
// isolated / guard flags, static FDB allow-entries) on behalf of the
// zero-capability Agent over a SO_PEERCRED-gated Unix socket,
// mirroring duck-route-launcher.
//
// The operation set is closed (see internal/brportlaunch): reads are
// unrestricted listings, mutations only succeed on interfaces that
// are currently bridge members (server-side /sys verification). The
// launcher never touches non-bridge interfaces, addresses or routes.
package main

import (
	"flag"
	"log"
	"os"

	"github.com/CrazyDuckLab/DuckOS/internal/brportlaunch"
)

func main() {
	listen := flag.String("listen", brportlaunch.DefaultSocket, "unix socket to serve")
	bridgeBin := flag.String("bridge", "/usr/sbin/bridge", "fixed bridge(8) binary path")
	agentUID := flag.Int("agent-uid", 0, "the only peer uid accepted (0 = this process uid)")
	ipBin := flag.String("ip", "/usr/sbin/ip", "fixed ip(8) path for VXLAN ops")
	ownedVxlan := flag.String("owned-vxlan", "", "ownership journal for launcher-created VXLAN devices (0600; required for VXLAN ops)")
	flag.Parse()
	if *agentUID == 0 {
		*agentUID = os.Getuid()
	}
	srv := &brportlaunch.Server{BridgeBinary: *bridgeBin, AgentUID: *agentUID, IpBinary: *ipBin, OwnedVxlanPath: *ownedVxlan}
	if err := srv.Listen(*listen); err != nil {
		log.Fatalf("duck-link-launcher: %v", err)
	}
	log.Printf("duck-link-launcher: serving scoped bridge-port state on %s", *listen)
	if err := srv.Serve(); err != nil {
		log.Fatalf("duck-link-launcher: %v", err)
	}
}
