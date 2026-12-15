package agent

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/identity"
	"github.com/CrazyDuckLab/DuckOS/internal/watchdog"
)

// WatchdogPath is the Agent IPC route for the watchdog surface.
const WatchdogPath = "/agent/v1/watchdog"

// WatchdogTimeout bounds one watchdog IPC call.
const WatchdogTimeout = 4 * time.Second

// WatchdogHost owns the watchdog instance and its IPC surface. The
// production targets observe the router's own dependencies through
// their existing read paths; none of them mutate state on Check.
type WatchdogHost struct {
	wd     *watchdog.Watchdog
	Access UPnPAccess
}

func NewWatchdogHost(wd *watchdog.Watchdog, acc UPnPAccess) *WatchdogHost {
	return &WatchdogHost{wd: wd, Access: acc}
}

// LauncherTarget observes the privileged nft launcher reachability.
type LauncherTarget struct{ available func() bool }

func (LauncherTarget) Name() string { return "nft-launcher" }
func (l LauncherTarget) Check(ctx context.Context) error {
	if l.available == nil || !l.available() {
		return errors.New("privileged nft launcher is not reachable")
	}
	return nil
}

// DiskTarget observes free space on the agent state directory.
type DiskTarget struct{ dir string }

func (DiskTarget) Name() string { return "state-disk" }
func (d DiskTarget) Check(ctx context.Context) error {
	var st syscallStatfs
	if err := statfsPath(d.dir, &st); err != nil {
		return err
	}
	free := st.Bavail * uint64(st.Bsize)
	if free < 128<<20 {
		return errors.New("state directory has less than 128 MiB free")
	}
	return nil
}

// LeaseFileTarget observes the dnsmasq lease file readability (the
// DHCP service's most basic liveness evidence available without
// systemctl from the agent's context).
type LeaseFileTarget struct{ path string }

func (LeaseFileTarget) Name() string { return "dhcp-leases" }
func (l LeaseFileTarget) Check(ctx context.Context) error {
	if _, err := os.Stat(l.path); err != nil {
		return errors.New("dnsmasq lease file is not present")
	}
	return nil
}

// ServeHTTP answers:
//
//	GET  /agent/v1/watchdog -> report
//	POST /agent/v1/watchdog/safe-mode/exit -> operator action
func (h *WatchdogHost) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if h.Access == nil {
		problem(w, 503, "watchdog_unauthorized_surface")
		return
	}
	if r.URL.EscapedPath() == WatchdogPath+"/safe-mode/exit" {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			problem(w, 405, "method_not_allowed")
			return
		}
		v := r.Header.Get("Authorization")
		if len(v) < 7 || v[:7] != "Bearer " {
			problem(w, 401, "unauthorized")
			return
		}
		if _, err := h.Access.Authorize(v[7:], identity.ConfigureNetwork); err != nil {
			problem(w, 403, "forbidden")
			return
		}
		if err := h.wd.ExitSafeMode(); err != nil {
			problem(w, 503, "watchdog_persist_failed")
			return
		}
		writeJSONAgent(w, 200, map[string]string{"status": "ok"})
		return
	}
	if r.URL.EscapedPath() != WatchdogPath || r.Method != http.MethodGet {
		problem(w, 404, "unknown_operation")
		return
	}
	if r.URL.RawQuery != "" || r.ContentLength != 0 {
		problem(w, 400, "invalid_request")
		return
	}
	v := r.Header.Get("Authorization")
	if len(v) < 7 || v[:7] != "Bearer " {
		problem(w, 401, "unauthorized")
		return
	}
	if _, err := h.Access.Authorize(v[7:], identity.Observe); err != nil {
		problem(w, 403, "forbidden")
		return
	}
	data, err := json.Marshal(h.wd.Report())
	if err != nil || len(data) > 64<<10 {
		problem(w, 503, "watchdog_limit")
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// DefaultWatchdog builds the production watchdog: observe-only
// targets plus the dnsmasq restart path through the owned service
// host. The launcher target observes reachability without mutating
// anything; the DNS service target restarts through the same
// systemctl boundary the managed routing adapter uses.
func DefaultWatchdog(launcherAvailable func() bool, stateDir, leaseFile string, dns *DNSServiceRestarter) *watchdog.Watchdog {
	targets := []watchdog.Target{
		LauncherTarget{available: launcherAvailable},
		DiskTarget{dir: stateDir},
		LeaseFileTarget{path: leaseFile},
	}
	if dns != nil {
		targets = append(targets, dns)
	}
	// The latch and the restart budgets are durable: a crashed agent
	// must not come back permissive, and a crashing service must not
	// get a fresh budget after every reboot.
	return watchdog.NewDurable(watchdog.Policy{}, 15*time.Second, stateDir, targets...)
}

// DNSServiceRestarter restarts the owned duck-dnsmasq unit through
// the DNSServiceHost boundary (capture, verified stop, verified
// start). It never resets failures or changes enablement.
type DNSServiceRestarter struct {
	host dnsRestartBoundary
}

type dnsRestartBoundary interface {
	RestartDNSService(ctx context.Context) error
	ObserveDNSService(ctx context.Context) error
}

func (d *DNSServiceRestarter) Name() string { return "dns-service" }
func (d *DNSServiceRestarter) Check(ctx context.Context) error {
	if d.host == nil {
		return errors.New("dns service boundary is not wired")
	}
	return d.host.ObserveDNSService(ctx)
}
func (d *DNSServiceRestarter) Restart(ctx context.Context) error {
	if d.host == nil {
		return errors.New("dns service boundary is not wired")
	}
	return d.host.RestartDNSService(ctx)
}
