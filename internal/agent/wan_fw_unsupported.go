//go:build !linux

// agent/wan_fw_unsupported.go: honest unsupported stubs for the
// privileged WAN and firewall-rules hosts. Their real implementations
// (wan_host.go, fw_host.go) drive Linux-only nftables / policy-routing
// state through the privileged launchers; on non-Linux hosts no
// constructor can produce a wired host, so the agent's nil wiring
// answers 503 before these methods are ever reached. The ServeHTTP
// bodies here never report success either — they answer with the
// same honest unavailability.
package agent

import (
	"errors"
	"net/http"
)

// The durable provider store is portable (wan_store.go): it works on
// every host, so the durability contract is testable off-Linux too.
// WanHost is stubbed on non-Linux; wan_host.go owns the real host.
type WanHost struct{}

// NewWanHost refuses honestly: the WAN host drives Linux-only policy
// routing and nft state.
func NewWanHost(*WanStore, UPnPAccess, *NetworkService, VaultSecretStore) (*WanHost, error) {
	return nil, errors.New("wan: host requires Linux")
}

// ServeHTTP answers honestly: the WAN host is not available here.
func (h *WanHost) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	fwrProblem(w, http.StatusServiceUnavailable, "unavailable", "WAN management is Linux-only.")
}

// FirewallRulesService is stubbed on non-Linux; fw_host.go owns the
// real host.
type FirewallRulesService struct{}

// NewFirewallRulesService refuses honestly: the typed firewall rule
// service drives Linux-only nftables through the privileged launcher.
func NewFirewallRulesService(_, _, _ string, _ UPnPAccess) (*FirewallRulesService, error) {
	return nil, errors.New("fwrules: service requires Linux")
}

// ServeHTTP answers honestly: the firewall-rules host is not
// available here.
func (h *FirewallRulesService) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	fwrProblem(w, http.StatusServiceUnavailable, "unavailable", "Firewall rule management is Linux-only.")
}
