//go:build linux

package main

import (
	"context"
	"os"
	"strconv"
	"strings"

	"github.com/CrazyDuckLab/DuckOS/internal/model"
	"github.com/CrazyDuckLab/DuckOS/internal/observe"
)

// linuxHistorySampler produces one bounded metrics point from the
// real overview collector plus the kernel's own interface counters.
// Every value is observed; a failed read leaves its field empty
// instead of being fabricated.
type overviewObserver interface {
	Overview(context.Context) (model.Overview, error)
}

func linuxHistorySampler(observer overviewObserver, rttProvider func() map[string]int64) func(context.Context) (observe.Sample, error) {
	return func(ctx context.Context) (observe.Sample, error) {
		overview, err := observer.Overview(ctx)
		if err != nil {
			return observe.Sample{}, err
		}
		sample := observe.Sample{
			At:            overview.ObservedAt.Unix(),
			CpuPercent:    overview.CPU.UsagePercent,
			MemUsedBytes:  overview.Memory.UsedBytes,
			MemTotalBytes: overview.Memory.TotalBytes,
			UptimeSeconds: overview.System.UptimeSeconds,
			Ifaces:        map[string]observe.IfaceCounters{},
		}
		for name, counters := range readProcNetDev() {
			sample.Ifaces[name] = counters
		}
		if rttProvider != nil {
			sample.WANRTTUS = rttProvider()
		}
		return sample, nil
	}
}

// readProcNetDev parses the kernel's interface counters. Malformed
// lines are skipped: counters are best-effort evidence, never a
// reason to fail the sample.
func readProcNetDev() map[string]observe.IfaceCounters {
	raw, err := os.ReadFile("/proc/net/dev")
	if err != nil {
		return nil
	}
	out := map[string]observe.IfaceCounters{}
	for _, line := range strings.Split(string(raw), "\n") {
		idx := strings.Index(line, ":")
		if idx < 0 {
			continue
		}
		name := strings.TrimSpace(line[:idx])
		fields := strings.Fields(line[idx+1:])
		if len(fields) < 9 || name == "" {
			continue
		}
		rx, err1 := strconv.ParseUint(fields[0], 10, 64)
		tx, err2 := strconv.ParseUint(fields[8], 10, 64)
		if err1 != nil || err2 != nil {
			continue
		}
		out[name] = observe.IfaceCounters{RxBytes: rx, TxBytes: tx}
	}
	return out
}
