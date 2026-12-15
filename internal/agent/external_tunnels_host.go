// agent/external_tunnels_host.go: the external tunnel detection
// surface (P052). Detects externally-managed tunnel daemons on the
// host by binary presence and kernel state: netbird, tailscale,
// wireguard-go peers, and generic wg-quick interfaces. DuckOS does
// not manage these daemons — the surface reports what is installed
// and what the kernel observes, with honest absence. Detection is
// read-only; lifecycle management of external daemons is out of
// scope and stated as such.
package agent

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"
)

// ExternalTunnelsPath is the Agent IPC route for the surface.
const ExternalTunnelsPath = "/agent/v1/external-tunnels"

// ExternalTunnelsTimeout bounds one detection pass.
const ExternalTunnelsTimeout = 5 * time.Second

// ExternalDaemon is one detected external tunnel integration.
type ExternalDaemon struct {
	Name string `json:"name"`
	// Installed: the daemon binary is present on the host.
	Installed bool `json:"installed"`
	// Running: the process was observed in the kernel (best-effort
	// via /proc scan — no signal is sent).
	Running bool   `json:"running"`
	Detail  string `json:"detail,omitempty"`
}

// ExternalTunnelsSnapshot is the bounded payload.
type ExternalTunnelsSnapshot struct {
	SchemaVersion int              `json:"schemaVersion"`
	Daemons       []ExternalDaemon `json:"daemons"`
	KernelLinks   []string         `json:"kernelLinks"`
	Supported     bool             `json:"supported"`
	Reason        string           `json:"reason,omitempty"`
	// ManagedByDuckOS is honestly false: external daemons are
	// explicitly outside the DuckOS lifecycle.
	ManagedByDuckOS bool `json:"managedByDuckOS"`
}

// externalToolRunner is the exec seam (tests inject fakes).
type externalToolRunner interface {
	Run(ctx context.Context, name string, args ...string) ([]byte, error)
	Stat(path string) (bool, error)
	ListProc() ([]string, error)
}

type osExternalRunner struct{}

func (osExternalRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	ctx2, cancel := context.WithTimeout(ctx, ExternalTunnelsTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx2, name, args...)
	cmd.Env = []string{"PATH=/usr/bin:/usr/sbin:/bin:/sbin", "LANG=C", "LC_ALL=C"}
	return cmd.Output()
}
func (osExternalRunner) Stat(path string) (bool, error) {
	if _, err := os.Stat(path); err == nil {
		return true, nil
	}
	return false, nil
}
func (osExternalRunner) ListProc() ([]string, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		raw, err := os.ReadFile("/proc/" + e.Name() + "/comm")
		if err != nil {
			continue
		}
		names = append(names, strings.TrimSpace(string(raw)))
	}
	return names, nil
}

// ExternalTunnelsHost owns the detection surface.
type ExternalTunnelsHost struct {
	runner externalToolRunner
	now    func() time.Time
}

// NewExternalTunnelsHost wires the production host.
func NewExternalTunnelsHost() *ExternalTunnelsHost {
	return &ExternalTunnelsHost{runner: osExternalRunner{}, now: time.Now}
}

// Detect runs the detection pass. Only daemons with real candidate
// binaries on this host are probed; everything else is honest
// absence.
func (h *ExternalTunnelsHost) Detect(ctx context.Context) ExternalTunnelsSnapshot {
	snap := ExternalTunnelsSnapshot{
		SchemaVersion:   1,
		Daemons:         []ExternalDaemon{},
		KernelLinks:     []string{},
		ManagedByDuckOS: false,
	}
	candidates := []struct {
		name     string
		binaries []string
		comm     string
	}{
		{"netbird", []string{"/usr/bin/netbird", "/usr/local/bin/netbird"}, "netbird"},
		{"tailscale", []string{"/usr/bin/tailscale", "/usr/sbin/tailscale"}, "tailscaled"},
	}
	for _, c := range candidates {
		d := ExternalDaemon{Name: c.name}
		for _, b := range c.binaries {
			if installed, _ := h.runner.Stat(b); installed {
				d.Installed = true
				break
			}
		}
		procs, err := h.runner.ListProc()
		if err == nil {
			for _, p := range procs {
				if p == c.comm {
					d.Running = true
					break
				}
			}
		}
		if d.Installed {
			if args := diagDetailArgs(c.name); args != nil {
				out, err := h.runner.Run(ctx, c.binaries[0], args...)
				if err == nil && len(out) > 0 && len(out) < 8<<10 {
					d.Detail = strings.TrimSpace(string(out))
					if len(d.Detail) > 240 {
						d.Detail = d.Detail[:240]
					}
				}
			}
		}
		snap.Daemons = append(snap.Daemons, d)
	}
	// Kernel links: wireguard-type interfaces not owned by the DuckOS
	// wg manager are the observable state of external wireframe
	// tunnels (wg-quick, netbird, tailscale all create them).
	raw, err := h.runner.Run(ctx, "ip", "-j", "link", "show", "type", "wireguard")
	if err == nil {
		var links []struct {
			Ifname string `json:"ifname"`
		}
		if json.Unmarshal(raw, &links) == nil {
			for _, l := range links {
				name := l.Ifname
				if strings.HasPrefix(name, "wg-") && len(name) > 3 {
					continue // DuckOS-managed naming
				}
				if name == "wg0" {
					continue // legacy default name — ambiguous, skip
				}
				snap.KernelLinks = append(snap.KernelLinks, name)
			}
		}
	}
	snap.Supported = true
	return snap
}

// diagDetailArgs returns the status subcommand for an installed daemon.
func diagDetailArgs(name string) []string {
	switch name {
	case "netbird":
		return []string{"status", "--detail"}
	case "tailscale":
		return []string{"status"}
	}
	return nil
}

// ServeExternalTunnels answers GET /agent/v1/external-tunnels.
func (h *ExternalTunnelsHost) ServeExternalTunnels(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		problem(w, 405, "method_not_allowed")
		return
	}
	if r.URL.RawQuery != "" || r.ContentLength != 0 {
		problem(w, 400, "invalid_request")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), ExternalTunnelsTimeout)
	defer cancel()
	snap := h.Detect(ctx)
	data, err := json.Marshal(snap)
	if err != nil || len(data) > 128<<10 {
		problem(w, 503, "external_tunnels_limit")
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}
