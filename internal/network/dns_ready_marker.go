// dns_ready_marker.go: the readiness marker the duck-dnsmasq unit's
// ConditionPathExists consumes. The docs contract (docs/user/
// dns-dhcp.md) promises the marker under /run/duckos-agent, but no
// code produced it — the unit's start skipped ("unmet condition") on
// every enable, and a fresh apply converged into "DNS service did not
// reach requested lifecycle state". The AGENT owns /run/duckos-agent
// and the journaled configuration is the serving truth: the marker is
// created when the effective configuration renders serving DNS/DHCP
// listeners and removed when it does not, on every boot reconcile and
// every confirmed apply/restore, BEFORE the service lifecycle runs.
package network

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// StandardDNSReadyMarker is the fixed marker path the unit's
// ConditionPathExists consumes. dnsReadyMarkerPath is the seam the
// tests redirect to a temp dir (the real path is root-owned runtime
// state the unit tests must not touch).
const StandardDNSReadyMarker = "/run/duckos-agent/network-ready"

var dnsReadyMarkerPath = StandardDNSReadyMarker

// SyncDNSReadyMarker creates (serve=true) or removes (serve=false) the
// readiness marker. evidence names the revision the decision came from
// so the marker doubles as honest on-disk evidence. A removal of an
// absent marker is a no-op; a creation failure surfaces (the unit's
// start would skip without it — a silent absence would fake a clean
// converge).
func SyncDNSReadyMarker(serve bool, evidence string) error {
	dir := filepath.Dir(dnsReadyMarkerPath)
	if _, err := os.Stat(dir); err != nil {
		return fmt.Errorf("DNS ready marker: runtime dir unavailable: %w", err)
	}
	if !serve {
		if err := os.Remove(dnsReadyMarkerPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("DNS ready marker: remove: %w", err)
		}
		return nil
	}
	content := []byte(fmt.Sprintf("revision=%s\n", evidence))
	tmp := dnsReadyMarkerPath + ".tmp"
	if err := os.WriteFile(tmp, content, 0o644); err != nil {
		return fmt.Errorf("DNS ready marker: write: %w", err)
	}
	if err := os.Rename(tmp, dnsReadyMarkerPath); err != nil {
		return fmt.Errorf("DNS ready marker: rename: %w", err)
	}
	return nil
}
