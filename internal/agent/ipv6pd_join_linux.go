//go:build linux

// ipv6pd_join_linux.go: the IPV6_JOIN_GROUP socket option via x/sys.
package agent

import (
	"golang.org/x/sys/unix"
)

// setIPv6JoinGroup joins the multicast group on the socket fd.
func setIPv6JoinGroup(fd uintptr, mreq *unix.IPv6Mreq) error {
	return unix.SetsockoptIPv6Mreq(int(fd), unix.IPPROTO_IPV6, unix.IPV6_JOIN_GROUP, mreq)
}
