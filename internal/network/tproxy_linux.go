//go:build linux

package network

import (
	"context"
	"net"
	"syscall"
)

// udpTPROXYCapable probes whether this process can set IP_TRANSPARENT
// on a UDP socket — exactly the capability the xray child needs to
// own the transparent UDP listener. The probe is honest: it never
// assumes, it asks the kernel.
func udpTPROXYCapable(ctx context.Context) bool {
	conn, err := net.ListenUDP("udp", nil)
	if err != nil {
		return false
	}
	defer conn.Close()
	raw, err := conn.SyscallConn()
	if err != nil {
		return false
	}
	var ok, inner bool
	_ = raw.Control(func(fd uintptr) {
		err := syscall.SetsockoptInt(int(fd), syscall.IPPROTO_IP, syscall.IP_TRANSPARENT, 1)
		inner = err == nil
	})
	ok = inner
	return ok
}
