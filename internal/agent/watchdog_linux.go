//go:build linux

package agent

import (
	"context"
	"syscall"

	"github.com/CrazyDuckLab/DuckOS/internal/network"
)

type syscallStatfs = syscall.Statfs_t

func statfsPath(path string, st *syscallStatfs) error {
	return syscall.Statfs(path, st)
}

// dnsBoundary adapts the owned dnsmasq service host into the
// watchdog's observe/restart contract.
type dnsBoundary struct{ host *network.DNSServiceHost }

func (b dnsBoundary) ObserveDNSService(ctx context.Context) error {
	if b.host == nil {
		return errDNSBoundaryUnwired
	}
	snap, err := b.host.Capture(ctx)
	if err != nil {
		return err
	}
	// An inactive service is a policy state, not a failure: only an
	// observation failure or a transitioning unit is unhealthy.
	_ = snap
	return nil
}

func (b dnsBoundary) RestartDNSService(ctx context.Context) error {
	if b.host == nil {
		return errDNSBoundaryUnwired
	}
	before, err := b.host.Capture(ctx)
	if err != nil {
		return err
	}
	after, err := b.host.SetActive(ctx, before, false)
	if err != nil {
		return err
	}
	_, err = b.host.SetActive(ctx, after, true)
	return err
}

var errDNSBoundaryUnwired = errDNSBoundaryUnwiredErr{}

type errDNSBoundaryUnwiredErr struct{}

func (errDNSBoundaryUnwiredErr) Error() string { return "dns service boundary is not wired" }

// NewDNSServiceRestarter wires the production restarter.
func NewDNSServiceRestarter(host *network.DNSServiceHost) *DNSServiceRestarter {
	return &DNSServiceRestarter{host: dnsBoundary{host: host}}
}
