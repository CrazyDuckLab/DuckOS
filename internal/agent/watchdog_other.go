//go:build !linux

package agent

import (
	"context"
	"errors"
)

type syscallStatfs struct{ Bavail, Bsize uint64 }

func statfsPath(path string, st *syscallStatfs) error {
	return errors.New("watchdog: filesystem observation requires Linux")
}

type dnsBoundary struct{}

func (dnsBoundary) ObserveDNSService(ctx context.Context) error {
	return errors.New("watchdog: dns service observation requires Linux")
}
func (dnsBoundary) RestartDNSService(ctx context.Context) error {
	return errors.New("watchdog: dns service restart requires Linux")
}

func NewDNSServiceRestarter() *DNSServiceRestarter { return &DNSServiceRestarter{} }
