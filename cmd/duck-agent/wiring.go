// wiring.go: the production access wiring for the Agent handler,
// extracted from main() so the composition regression can execute the
// exact helper main calls. EnableNetworkAccess is unconditional — the
// network mutation surface must stay re-authorized even when the
// optional QoS service fails to initialize.
package main

import (
	"github.com/CrazyDuckLab/DuckOS/internal/agent"
)

// wireAgentAccess wires the unconditional and optional access surfaces
// of the Agent handler. qosWired reports whether the QoS service came
// up; its branch only affects QoS access.
func wireAgentAccess(h *agent.Handler, networkAccess agent.UPnPAccess, qosHost *agent.QoSHost, qosWired bool) {
	// Unconditional: network mutations are re-authorized against the
	// forwarded operator identity regardless of QoS availability.
	h.EnableNetworkAccess(networkAccess)
	if qosWired && qosHost != nil {
		h.EnableQoS(qosHost)
		h.EnableQoSAccess(networkAccess)
	}
}
