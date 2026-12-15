//go:build !linux

// upnp/nftables_other.go: honest unsupported stub for the nftables
// backend (nftables_linux.go). The composition root's error path
// selects UnavailableBackend when this constructor refuses, so the
// runtime reports "backend unavailable" instead of pretending.
package upnp

import (
	"errors"
	"net"
)

// NftablesBackend is the stub stand-in for the Linux backend.
type NftablesBackend struct{}

// NewNftablesBackend refuses honestly on non-Linux hosts.
func NewNftablesBackend(_ string) (*NftablesBackend, error) {
	return nil, errors.New("upnp: nftables backend requires Linux")
}

// Add refuses honestly.
func (b *NftablesBackend) Add(Mapping) error {
	return errors.New("upnp: nftables backend requires Linux")
}

// Remove refuses honestly.
func (b *NftablesBackend) Remove(string) error {
	return errors.New("upnp: nftables backend requires Linux")
}

// AllowListen reports false truthfully: nothing is ever trusted here.
func (b *NftablesBackend) AllowListen(string, net.Addr) bool { return false }

// TrustIface is a no-op: there is no nft state to trust into.
func (b *NftablesBackend) TrustIface(string) {}

// UntrustIface is a no-op for the same reason.
func (b *NftablesBackend) UntrustIface(string) {}
