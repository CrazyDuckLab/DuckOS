//go:build linux

package main

import (
	"context"
	"testing"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/model"
)

type fakeOverviewObserver struct{}

func (fakeOverviewObserver) Overview(ctx context.Context) (model.Overview, error) {
	cpu := 42.5
	return model.Overview{
		ObservedAt: time.Now(),
		CPU:        model.CPU{UsagePercent: &cpu},
		Memory:     model.Memory{UsedBytes: 100, TotalBytes: 400},
		System:     model.System{UptimeSeconds: 60},
	}, nil
}

func TestLinuxHistorySamplerObservesRealCounters(t *testing.T) {
	// The sampler reads /proc/net/dev on the real host; on the test
	// host it must produce a sample with at least the loopback
	// counters and no fabricated WAN latencies.
	s := linuxHistorySampler(fakeOverviewObserver{}, nil)
	sample, err := s(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if sample.CpuPercent == nil || *sample.CpuPercent != 42.5 {
		t.Fatalf("cpu must come from the overview: %+v", sample)
	}
	if sample.MemTotalBytes != 400 {
		t.Fatalf("memory must come from the overview: %+v", sample)
	}
	if len(sample.Ifaces) == 0 {
		t.Fatal("kernel counters must be observed from /proc/net/dev")
	}
	if sample.WANRTTUS != nil {
		t.Fatal("no RTT provider must yield no RTT map")
	}
}

func TestReadProcNetDevSkipsGarbage(t *testing.T) {
	// The real file is parsed; a missing file yields nil, not a fake.
	out := readProcNetDev()
	if out == nil {
		t.Skip("/proc/net/dev unavailable")
	}
	for name, c := range out {
		if name == "" {
			t.Fatal("empty interface name must be skipped")
		}
		_ = c
	}
}
