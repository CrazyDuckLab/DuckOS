//go:build !linux

// main_unsupported.go: the honest unsupported entry point. The
// scoped privileged tc launcher is a Linux-only daemon (SO_PEERCRED,
// tc(8) netlink traffic shaping and CAP_NET_ADMIN are Linux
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
	fmt.Fprintln(os.Stderr, "duck-tc-launcher: requires Linux; the scoped privileged traffic-shaping launcher is unsupported on this platform")
	os.Exit(1)
}
