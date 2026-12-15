//go:build linux

// agent/wan_diagnostics.go: bounded read-only diagnostics for a
// staged WAN provider. Everything here is observation: unit states
// from systemd, kernel truth for the dialled device. No credential
// material is ever included — references are echoed verbatim, and
// pppd secret files are never read back.
package agent

import (
	"context"
	"net/http"
	"os/exec"
	"strings"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/network"
	"github.com/CrazyDuckLab/DuckOS/internal/wan"
)

// pppUnitNames derives the systemd units a provider's dialer uses.
func pppUnitNames(p wan.Provider) []string {
	if p.Mode != wan.ModePPPoE && p.Mode != wan.ModeL2TP {
		return nil
	}
	if p.Mode == wan.ModeL2TP {
		return []string{"xl2tpd"}
	}
	return []string{"duckos-wan-" + p.ID + ".service"}
}

func unitActive(unit string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "systemctl", "is-active", unit).Output()
	state := strings.TrimSpace(string(out))
	if err != nil && state == "" {
		return "unknown"
	}
	if state == "" {
		state = "inactive"
	}
	return state
}

// handleDiagnostics reports, for one staged provider: the sanitized
// provider, the rendered ppp device name, dialer unit states and the
// kernel observation of the dialled device (addresses, default
// route, MTU). Tunnel establishment is asynchronous; a missing
// address with an active unit is a normal mid-negotiation state and
// the payload says so explicitly.
func (h *WanHost) handleDiagnostics(w http.ResponseWriter, r *http.Request, id string) {
	h.mu.Lock()
	providers := h.providers()
	h.mu.Unlock()
	var provider *wan.Provider
	for i := range providers {
		if providers[i].ID == id {
			provider = &providers[i]
			break
		}
	}
	if provider == nil {
		fwrProblem(w, 404, "not_found", "No staged provider with this id.")
		return
	}
	doc := map[string]any{
		"provider":   *provider,
		"observedAt": time.Now().UTC().Format(time.RFC3339),
	}
	if provider.Mode == wan.ModePPPoE || provider.Mode == wan.ModeL2TP {
		iface := network.Interface{ID: "wan-" + provider.ID}
		dev := network.PPPDeviceName(iface)
		doc["device"] = dev
		units := map[string]string{}
		for _, u := range pppUnitNames(*provider) {
			units[u] = unitActive(u)
		}
		doc["units"] = units
		if obs := wan.Observe(dev); len(obs) > 0 {
			doc["observation"] = obs[0]
		}
	}
	writeFwrJSON(w, http.StatusOK, doc)
}
