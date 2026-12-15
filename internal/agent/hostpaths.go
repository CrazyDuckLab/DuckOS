// agent/hostpaths.go: the IPC route prefixes and the shared problem
// writer for the WAN and firewall-rules hosts. Platform-neutral so
// the agent's routing surface is identical on every platform; the
// privileged host implementations remain Linux-only.
package agent

import (
	"encoding/json"
	"net/http"
)

// WanPath is the IPC route prefix.
const WanPath = "/agent/v1/wan"

// FirewallRulesPath is the IPC route prefix.
const FirewallRulesPath = "/agent/v1/fwrules"

// fwrProblem writes the canonical error envelope shared by the WAN
// and firewall-rules surfaces.
func fwrProblem(w http.ResponseWriter, status int, code, message string) {
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]string{"code": code, "message": message},
	})
}
