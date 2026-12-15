// frr/contract.go: the platform-neutral FRR contract — the IPC
// routes and size cap, the canonical pathspace pattern, the IPC DTOs
// consumed by the Agent's frr_host.go, and the typed config-error
// sentinel. These live apart from the Linux runtime so the contract
// is identical on every supported development host (bootstrap
// explicitly supports Darwin); the privileged runtime itself is
// Linux-only (runtime_linux.go, with the honest unsupported stub in
// runtime_unsupported.go).
package frr

import (
	"errors"
	"regexp"
	"time"
)

// FRRPath is the IPC route for FRR status (GET).
const FRRPath = "/agent/v1/frr"

// FRRApplyPath is the IPC route for staging a config
// (POST). Body is a Config JSON; response is the
// canonical lifecycle outcome.
const FRRApplyPath = "/agent/v1/frr/apply"

// FRRRollbackPath is the IPC route for rolling back
// to the previous config (POST). Body is {"reason": "..."}.
const FRRRollbackPath = "/agent/v1/frr/rollback"

// FRRConfirmPath commits the pending transaction inside its
// confirmation window.
const FRRConfirmPath = "/agent/v1/frr/confirm"

// ApplyMaxBytes is the per-request config size cap.
// The renderer's output is bounded; 1 MiB is generous.
const ApplyMaxBytes = 1 << 20

// pathspacePattern mirrors the canonical form vtysh /
// FRR daemons accept on -N.
var pathspacePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

// FRRStatusResponse is the JSON shape /agent/v1/frr returns.
type FRRStatusResponse struct {
	Version             int       `json:"version"`
	UpdatedAt           time.Time `json:"updatedAt"`
	Pathspace           string    `json:"pathspace"`
	SessionsEstablished int       `json:"sessionsEstablished"`
	RoutesInstalled     int       `json:"routesInstalled"`
	LastReload          time.Time `json:"lastReload"`
	LastError           string    `json:"lastError,omitempty"`
	Operator            string    `json:"operator,omitempty"`
}

// FRRLifecycleResponse is the JSON shape Apply / Rollback return.
type FRRLifecycleResponse struct {
	Version   int       `json:"version"`
	UpdatedAt time.Time `json:"updatedAt"`
	Result    string    `json:"result"`
	Reason    string    `json:"reason,omitempty"`
}

// ErrConfig is the typed error envelope for config
// rejection. Apply wraps the validator's error so
// callers can match on it.
var ErrConfig = errors.New("frr: config rejected")
