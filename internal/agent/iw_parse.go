// agent/iw_parse.go: the pure iw(8) output decoder. Parsing is
// platform-neutral (bytes in, model records out) so the regression
// tests run on every host; the iw invocation that produces the bytes
// stays Linux-only (wifi_stations_linux.go).
package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/hostapd"
)

// parseIwStations maps the iw JSON station list to the hostapd
// Station records. iw reports signal as a float dBm; the model keeps
// the integer part.
func parseIwStations(raw []byte, iface string) ([]hostapd.Station, error) {
	if !strings.HasPrefix(strings.TrimSpace(string(raw)), "[") {
		var out []hostapd.Station
		now := time.Now().UTC()
		for _, line := range strings.Split(string(raw), "\n") {
			f := strings.Fields(line)
			if len(f) == 0 {
				continue
			}
			if f[0] == "Station" && len(f) >= 2 {
				if _, err := net.ParseMAC(f[1]); err != nil {
					return nil, errors.New("iw: invalid station MAC")
				}
				out = append(out, hostapd.Station{MAC: strings.ToLower(f[1]), BSS: iface, ConnectedAt: now})
			}
			if len(out) > 0 && len(f) >= 2 && f[0] == "signal:" {
				n, err := strconv.Atoi(f[1])
				if err == nil {
					out[len(out)-1].Signal = n
				}
			}
			if len(out) > 0 && len(f) >= 3 && f[0] == "connected" && f[1] == "time:" {
				n, err := strconv.Atoi(f[2])
				if err == nil && n >= 0 && n <= 31536000 {
					out[len(out)-1].ConnectedAt = now.Add(-time.Duration(n) * time.Second)
				}
			}
		}
		if len(out) == 0 && strings.TrimSpace(string(raw)) != "" {
			return nil, errors.New("iw: unrecognized station dump")
		}
		return out, nil
	}
	var list []struct {
		MAC           string      `json:"mac"`
		Signal        json.Number `json:"signal"`
		ConnectedTime json.Number `json:"connected_time"`
		Tx            struct {
			Bitrate json.Number `json:"bitrate"`
		} `json:"tx"`
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		// An interface with zero stations prints nothing; iw -j emits
		// "[]" for empty output. Both are honest empty results.
		if strings.TrimSpace(string(raw)) == "" {
			return []hostapd.Station{}, nil
		}
		return nil, fmt.Errorf("iw: station dump is unreadable: %w", err)
	}
	out := make([]hostapd.Station, 0, len(list))
	now := time.Now().UTC()
	for _, st := range list {
		signal := 0
		if st.Signal != "" {
			if f, err := st.Signal.Float64(); err == nil {
				signal = int(f)
			}
		}
		connected := now
		if secs, err := st.ConnectedTime.Int64(); err == nil && secs > 0 {
			connected = now.Add(-time.Duration(secs) * time.Second)
		}
		out = append(out, hostapd.Station{
			MAC:         strings.ToLower(st.MAC),
			Signal:      signal,
			ConnectedAt: connected,
			BSS:         iface,
		})
	}
	return out, nil
}
