//go:build !linux

// frontend/listeners_other.go: honest unsupported stubs for the
// listener layer (listeners_linux.go). No sockets are opened; the
// snapshots report the truthful not-running state.
package frontend

import (
	"errors"

	"github.com/CrazyDuckLab/DuckOS/internal/upnp"
)

// NetworkProvider is the enabled-networks seam (shared with the
// Linux implementation).
type NetworkProvider interface {
	Networks() []upnp.Network
}

// IfaceResolver maps a stable network ref to the kernel interface
// name the trusted-LAN registry currently resolves it to. ok=false
// refuses the bind.
type IfaceResolver func(ref string) (string, bool)

// Frontends is the stub stand-in for the Linux listener layer.
type Frontends struct{}

// NewFrontends returns the stub layer.
func NewFrontends(_ *Server, _ NetworkProvider, _ IfaceResolver) *Frontends {
	return &Frontends{}
}

// ReconcileEnabled refuses honestly: there are no listeners to align.
func (f *Frontends) ReconcileEnabled() error {
	return errors.New("upnp frontends require Linux")
}

// StopAll is a no-op: nothing was ever started.
func (f *Frontends) StopAll() {}

// Snapshot reports the truthful not-running state.
func (f *Frontends) Snapshot() (FrontendsStatus, Status, []Rejection) {
	return FrontendsStatus{}, Status{}, nil
}
