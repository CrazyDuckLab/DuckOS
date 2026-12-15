//go:build !linux

// agent/wifi_stations_other.go: honest unsupported stub for the
// iw(8)-backed station observation. Clients are never synthesized;
// the caller degrades on the error.
package agent

import (
	"context"
	"errors"

	"github.com/CrazyDuckLab/DuckOS/internal/hostapd"
)

// IwStations refuses honestly on non-Linux hosts; the real observer
// lives in wifi_stations_linux.go.
type IwStations struct{}

// Stations refuses honestly: iw(8) observation is Linux-only.
func (s IwStations) Stations(context.Context, string) ([]hostapd.Station, error) {
	return nil, errors.New("iw: station observation requires Linux")
}
