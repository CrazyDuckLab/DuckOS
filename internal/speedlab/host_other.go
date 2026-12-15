//go:build !linux

// speedlab/host_other.go: honest unsupported stub for the probing
// host (speedlab_linux.go). Every probe refuses; nothing is
// fabricated.
package speedlab

import "errors"

// LinuxHost is the stub stand-in for the production host. It carries
// the Finalize seam the Manager wires so the neutral composition
// root compiles unchanged.
type LinuxHost struct {
	// Finalize, when set, receives the terminal Summary of
	// every collector goroutine. Nothing is ever collected here.
	Finalize func(id string, summary Summary)
}

// NewLinuxHost returns the unsupported host: the safe default (no
// probes) is also the only behaviour here.
func NewLinuxHost(_ RuntimeConfig) *LinuxHost { return &LinuxHost{} }

// Start refuses honestly.
func (h *LinuxHost) Start(Request) (ActiveRef, error) {
	return ActiveRef{}, errors.New("speedlab: probes require a Linux host")
}

// Status refuses honestly.
func (h *LinuxHost) Status(string) (State, Summary, error) {
	return StateFailed, Summary{}, errors.New("speedlab: probes require a Linux host")
}

// Cancel refuses honestly.
func (h *LinuxHost) Cancel(string) error {
	return errors.New("speedlab: probes require a Linux host")
}

// List reports the truthful empty set: nothing runs here.
func (h *LinuxHost) List() []ActiveRef { return nil }
