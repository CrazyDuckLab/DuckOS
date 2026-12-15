//go:build !linux

// network/adoption_other.go: the honest unsupported adopter for
// non-Linux hosts. Netlink link observation is Linux-only; on other
// platforms the adopter reports that no kernel link exists at any
// name, so the adoption boundary stays fail-closed (existing-link
// adoption cannot be cleared, kernel creation attempts are refused).
package network

// unsupportedLiveLinkAdopter reports no observable kernel links.
type unsupportedLiveLinkAdopter struct{}

// LookupLink reports that the kernel does not expose a link at the
// supplied name — the truthful answer where no netlink exists.
func (unsupportedLiveLinkAdopter) LookupLink(string) (LiveLinkIdentity, bool) {
	return LiveLinkIdentity{}, false
}

// NewNetlinkLiveLinkAdopter returns the unsupported adopter; the
// netlink-backed production adopter lives in adoption_linux.go.
func NewNetlinkLiveLinkAdopter() LiveLinkAdopter {
	return unsupportedLiveLinkAdopter{}
}
