// agent/acceptance_host.go: the lab / acceptance surface (P093).
// The acceptance package defines the canonical scenario catalog
// (AllScenarios) and the in-process runner (RunInProcess): locally
// runnable scenarios execute against production packages inside
// the agent, and OS/hardware-level scenarios report skip until an
// isolated target (registered test VM) exists. The page states
// both halves instead of implying every scenario ran.
package agent

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/acceptance"
	"github.com/CrazyDuckLab/DuckOS/internal/identity"
)

// AcceptancePath is the Agent IPC route for the acceptance surface.
const AcceptancePath = "/agent/v1/acceptance"

// AcceptanceScenario is one catalog entry.
type AcceptanceScenario struct {
	ID          string `json:"id"`
	Description string `json:"description"`
}

// AcceptanceStatus is the bounded payload.
type AcceptanceStatus struct {
	SchemaVersion int                  `json:"schemaVersion"`
	Scenarios     []AcceptanceScenario `json:"scenarios"`
	// RunnerImplemented is true: the in-process scenarios execute
	// inside the agent. OS-level scenarios still require an
	// isolated target and report skip.
	RunnerImplemented bool                `json:"runnerImplemented"`
	Reason            string              `json:"reason,omitempty"`
	LastRun           []acceptance.Result `json:"lastRun,omitempty"`
	LastRunAt         string              `json:"lastRunAt,omitempty"`
}

// acceptanceRunnerState retains the latest in-process run.
var acceptanceRunnerState struct {
	mu      sync.Mutex
	lastRun []acceptance.Result
	lastAt  string
}

// scenarioCatalog is the operator-facing description per scenario.
var scenarioCatalog = map[acceptance.ScenarioID]string{
	acceptance.ScenarioWANReplacement:    "WAN replacement: the uplink changes and the router converges without management loss",
	acceptance.ScenarioCGNATChange:       "CGNAT change: the carrier moves the uplink into/out of CGNAT and the router reports the transition",
	acceptance.ScenarioACMESuccess:       "ACME success: a certificate is issued through the configured DNS provider",
	acceptance.ScenarioACMEFailure:       "ACME failure: provider errors are bounded and the previous certificate stays active",
	acceptance.ScenarioInvalidCert:       "Invalid certificate: a malformed certificate is refused without breaking TLS service",
	acceptance.ScenarioDomainChange:      "Domain change: publishing domain changes propagate to listeners and DNS",
	acceptance.ScenarioDependencyDelete:  "Dependency delete: deleting an object with dependents is refused or cascades safely",
	acceptance.ScenarioRestoreOnNewHW:    "Restore on new hardware: a backup restores on different hardware with the vault workflow",
	acceptance.ScenarioSafeApplyLoss:     "Safe Apply management loss: confirmation window expiry rolls back safely",
	acceptance.ScenarioUpdateMigFailure:  "Update/migration failure: a failed update keeps the previous release active",
	acceptance.ScenarioStorageFull:       "Storage full: the router degrades honestly when the state disk is exhausted",
	acceptance.ScenarioDisabledNotFailed: "Disabled vs failed: a disabled service is reported as disabled, not failed",
	acceptance.ScenarioWGAccessChange:    "WireGuard access change: peer access changes take effect without management loss",
	acceptance.ScenarioTemporaryAccess:   "Temporary access: temporary credentials expire and revoke cleanly",
	acceptance.ScenarioPublishIntent:     "Publish intent: publishing a service creates the full rule/NAT chain",
	acceptance.ScenarioOverlappingNets:   "Overlapping networks: overlapping subnets are detected and refused",
	acceptance.ScenarioIPv6Parity:        "IPv6 parity: every IPv4 flow has the declared IPv6 counterpart",
	acceptance.ScenarioBackupWANModem:    "Backup WAN modem: failover and failback between uplinks",
	acceptance.ScenarioFactoryReset:      "Factory reset: reset returns to first-run without orphaned state",
}

// AcceptanceCatalog assembles the catalog payload.
func buildAcceptanceCatalog() AcceptanceStatus {
	st := AcceptanceStatus{
		SchemaVersion:     1,
		Scenarios:         []AcceptanceScenario{},
		RunnerImplemented: true,
		Reason:            "in-process scenarios run inside the agent against production packages; OS/hardware scenarios require an isolated target and report skip",
	}
	for _, id := range acceptance.AllScenarios() {
		st.Scenarios = append(st.Scenarios, AcceptanceScenario{
			ID:          string(id),
			Description: scenarioCatalog[id],
		})
	}
	acceptanceRunnerState.mu.Lock()
	st.LastRun = acceptanceRunnerState.lastRun
	st.LastRunAt = acceptanceRunnerState.lastAt
	acceptanceRunnerState.mu.Unlock()
	return st
}

// runAcceptanceInProcess executes the locally runnable scenarios
// and retains the results (bounded to the registry size).
func runAcceptanceInProcess() []acceptance.Result {
	results := acceptance.RunInProcess(context.Background())
	acceptanceRunnerState.mu.Lock()
	acceptanceRunnerState.lastRun = results
	acceptanceRunnerState.lastAt = time.Now().UTC().Format(time.RFC3339)
	acceptanceRunnerState.mu.Unlock()
	return results
}

// ServeAcceptance answers GET /agent/v1/acceptance and
// POST /agent/v1/acceptance/run (ConfigureNetwork).
func (h *Handler) ServeAcceptance(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	path := r.URL.EscapedPath()
	if path == AcceptancePath+"/run" {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			problem(w, 405, "method_not_allowed")
			return
		}
		if !h.authorizeAcceptanceRun(w, r) {
			return
		}
		results := runAcceptanceInProcess()
		writeJSONAgent(w, 200, map[string]any{
			"schemaVersion": 1,
			"results":       results,
			"ranAt":         time.Now().UTC().Format(time.RFC3339),
		})
		return
	}
	if path != AcceptancePath {
		problem(w, 404, "unknown_operation")
		return
	}
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		problem(w, 405, "method_not_allowed")
		return
	}
	if r.URL.RawQuery != "" || r.ContentLength != 0 {
		problem(w, 400, "invalid_request")
		return
	}
	writeJSONAgent(w, 200, buildAcceptanceCatalog())
}

// authorizeAcceptanceRun gates scenario runs on ConfigureNetwork.
func (h *Handler) authorizeAcceptanceRun(w http.ResponseWriter, r *http.Request) bool {
	if h.acceptanceAccess == nil {
		problem(w, 503, "acceptance_unauthorized_surface")
		return false
	}
	v := r.Header.Get("Authorization")
	if len(v) < 7 || v[:7] != "Bearer " {
		problem(w, 401, "unauthorized")
		return false
	}
	if _, err := h.acceptanceAccess.Authorize(v[7:], identity.ConfigureNetwork); err != nil {
		problem(w, 403, "forbidden")
		return false
	}
	return true
}
