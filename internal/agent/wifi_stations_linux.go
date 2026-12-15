//go:build linux

// agent/wifi_stations_linux.go: associated-station observation through
// the fixed iw binary. The output is bounded JSON; unparseable output
// is an error the caller degrades on, never synthesized clients.
package agent

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/hostapd"
)

// IwStations observes associated clients on one interface.
type IwStations struct {
	// Run overrides command execution (tests). Nil uses the fixed
	// resolution.
	Run func(ctx context.Context, name string, args ...string) ([]byte, error)
}

func (s IwStations) Stations(ctx context.Context, iface string) ([]hostapd.Station, error) {
	if !wifiInterfaceName.MatchString(iface) {
		return nil, fmt.Errorf("iw: interface name %q is not canonical", iface)
	}
	run := s.Run
	if run == nil {
		binary := ""
		for _, fixed := range []string{"/usr/sbin/iw", "/usr/bin/iw"} {
			if _, err := os.Stat(fixed); err == nil {
				binary = fixed
				break
			}
		}
		if binary == "" {
			return nil, fmt.Errorf("iw is not installed")
		}
		run = func(ctx context.Context, _ string, args ...string) ([]byte, error) {
			ctx2, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx2, binary, args...)
			cmd.Env = []string{"LANG=C", "LC_ALL=C", "PATH=/usr/bin:/usr/sbin"}
			return cmd.Output()
		}
	}
	raw, err := run(ctx, "iw", "dev", iface, "station", "dump")
	if err != nil {
		return nil, err
	}
	if len(raw) > 256<<10 {
		return nil, fmt.Errorf("iw station dump exceeds bound")
	}
	return parseIwStations(raw, iface)
}

// parseIwStations lives in iw_parse.go (platform-neutral pure
// decoding) so the regression tests run on every host.
