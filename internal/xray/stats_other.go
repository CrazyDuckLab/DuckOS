//go:build !linux

// xray/stats_other.go: honest unsupported stub for the subprocess
// stats collector (stats_linux.go). There is no xray subprocess to
// query on non-Linux hosts; every collection round refuses.
package xray

import (
	"context"
	"errors"
	"time"
)

// StatsCollectorOptions mirrors the Linux options so the neutral
// composition root compiles unchanged.
type StatsCollectorOptions struct {
	// Bin is the xray binary path (unused here).
	Bin string
	// Server is the stats API address (unused here).
	Server string
	// Timeout bounds one collection round (unused here).
	Timeout time.Duration
}

// NewSubprocessStatsCollector returns a Collector whose rounds refuse
// honestly.
func NewSubprocessStatsCollector(_ StatsCollectorOptions) Collector {
	return func(context.Context) (StatsSnapshot, error) {
		return StatsSnapshot{}, errors.New("xray: stats collection requires Linux")
	}
}
