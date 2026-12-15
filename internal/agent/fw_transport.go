// agent/fw_transport.go: the launcher seam for the agent's nftables
// surfaces (firewall adapter + read-only observation hosts). The
// package-level var exists so tests can point it at a socket-backed
// fake launcher; production returns the launcher Unix-socket client,
// which fails honestly when the privileged launcher is absent.
package agent

import "github.com/CrazyDuckLab/DuckOS/internal/nftlaunch"

// nftClient returns the launcher transport. Package-level var so
// tests can point it at a socket-backed fake launcher.
var nftClient = func() fwLauncherTransport { return nftlaunch.NewClient() }

// fwLauncherTransport is the launcher seam for the agent's nftables
// surfaces (firewall adapter + read-only observation hosts).
type fwLauncherTransport interface {
	Check(batch []byte) error
	Apply(batch []byte) error
	ListTableJSON(family, table string) ([]byte, error)
	ListRulesetJSON() ([]byte, error)
}
