//go:build !linux

package network

import (
	"context"
	"errors"
)

// Non-linux builds carry no dialer runtime: the adapter must never be
// handed a configuration that needs one, and preflight refuses any
// PPP candidate before this stub could even be consulted.
type SystemdPPPController struct{}

func (SystemdPPPController) Reconcile(context.Context, map[string]string, map[string]string) error {
	return errors.New("PPP runtime is linux-only")
}

func (SystemdPPPController) Verify(context.Context, map[string]string) error {
	return errors.New("PPP runtime is linux-only")
}

// NewSystemdPPPController returns the non-Linux controller stub. Its
// Reconcile / Verify refuse honestly, and preflight refuses any PPP
// candidate before this stub could even be consulted; the real
// systemd-backed controller lives in ppp_control_linux.go.
func NewSystemdPPPController() *SystemdPPPController {
	return &SystemdPPPController{}
}
