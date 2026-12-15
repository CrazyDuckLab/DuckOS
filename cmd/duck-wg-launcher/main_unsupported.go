//go:build !linux

// main_unsupported.go: the honest unsupported entry point. The
// privileged WireGuard launcher is a Linux-only daemon (SO_PEERCRED,
// ip(8)/wg(8) netlink and CAP_NET_ADMIN are Linux concepts); on
// non-Linux hosts the command must not pretend to serve. The wire
// protocol (protocol.go) and its validation tests are
// platform-neutral and keep running everywhere; the real entry point
// is main.go under //go:build linux.
package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "duck-wg-launcher: requires Linux; the privileged WireGuard launcher is unsupported on this platform")
	os.Exit(1)
}
