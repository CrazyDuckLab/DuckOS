//go:build !linux

// main_unsupported.go: the honest unsupported entry point. The
// scoped privileged bridge-port launcher is a Linux-only daemon
// (SO_PEERCRED, bridge(8)/ip(8) netlink and CAP_NET_ADMIN are Linux
// concepts); on non-Linux hosts the command must not pretend to
// serve. check.sh keeps the tree compiling on Darwin for
// development; the real entry point is main.go under //go:build
// linux.
package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "duck-link-launcher: requires Linux; the scoped privileged bridge-port launcher is unsupported on this platform")
	os.Exit(1)
}
