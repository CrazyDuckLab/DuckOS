//go:build !linux

// upnp/runtime_other.go: honest unsupported stub for the UPnP runtime
// (runtime.go is Linux-only). The composition root wires this stub
// so the IPC surface stays consistent: observations report the
// truthful empty state, every mutation refuses, and the nftables
// backend constructor upstream already fell back to the honest
// UnavailableBackend.
package upnp

import (
	"context"
	"errors"
)

// Runtime is the non-Linux stub. No listeners are opened and no
// firewall state is touched.
type Runtime struct{}

// NewRuntime returns the stub runtime.
func NewRuntime(_ *Manager, _ NetworkBackend) *Runtime { return &Runtime{} }

// Start is a no-op: nothing listens on non-Linux hosts.
func (r *Runtime) Start(context.Context) {}

// EnableNetwork refuses honestly.
func (r *Runtime) EnableNetwork(Network, string) error {
	return errors.New("upnp: runtime requires Linux")
}

// DisableNetwork is a no-op: nothing was ever enabled here.
func (r *Runtime) DisableNetwork(string) {}

// Networks reports the truthful empty set.
func (r *Runtime) Networks() []Network { return nil }

// Mappings reports the truthful empty set.
func (r *Runtime) Mappings() []Mapping { return nil }

// RevokeMapping is a no-op: nothing was ever created here.
func (r *Runtime) RevokeMapping(string) {}

// AddMapping refuses honestly.
func (r *Runtime) AddMapping(Mapping, string) error {
	return errors.New("upnp: runtime requires Linux")
}

// Stats reports the truthful zero counters.
func (r *Runtime) Stats() RuntimeStats { return RuntimeStats{} }

// TrustIface is a no-op: there is no backend to trust an interface.
func (r *Runtime) TrustIface(string) {}

// UntrustIface is a no-op for the same reason.
func (r *Runtime) UntrustIface(string) {}
