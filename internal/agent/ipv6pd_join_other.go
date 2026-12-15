//go:build !linux

// ipv6pd_join_other.go: non-Linux placeholder (the WAN PD service is
// Linux-only; compilation elsewhere stays honest). The signature
// mirrors the Linux join so the platform-neutral caller compiles
// unchanged; the operation itself refuses honestly.
package agent

import (
	"errors"

	"golang.org/x/sys/unix"
)

func setIPv6JoinGroup(fd uintptr, mreq *unix.IPv6Mreq) error {
	_ = fd
	_ = mreq
	return errors.New("ipv6pd: multicast join is Linux-only")
}
