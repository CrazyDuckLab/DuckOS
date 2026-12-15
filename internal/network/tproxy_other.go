//go:build !linux

package network

import "context"

// udpTPROXYCapable refuses on non-Linux hosts.
func udpTPROXYCapable(ctx context.Context) bool { return false }
