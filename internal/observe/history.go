// Package observe: bounded metrics history.
//
// History keeps a fixed-size ring of samples so historical views can
// exist without unbounded retention. The ring is the whole storage
// contract: old samples are dropped, never persisted to disk, and the
// dropped count is visible so a reader can tell how much was lost.
package observe

import (
	"sync"
)

// IfaceCounters holds the per-interface traffic deltas the sampler
// observed. Absolute counters come from the kernel; the sampler is
// responsible for any rate computation.
type IfaceCounters struct {
	RxBytes uint64 `json:"rxBytes"`
	TxBytes uint64 `json:"txBytes"`
}

// Sample is one bounded metrics point.
type Sample struct {
	At            int64                    `json:"at"`
	CpuPercent    *float64                 `json:"cpuPercent,omitempty"`
	MemUsedBytes  uint64                   `json:"memUsedBytes"`
	MemTotalBytes uint64                   `json:"memTotalBytes"`
	UptimeSeconds float64                  `json:"uptimeSeconds"`
	Ifaces        map[string]IfaceCounters `json:"ifaces"`
	// WANRTTUS carries the health monitor's latest per-member round
	// trip (member id → microseconds). Empty when multi-WAN is not
	// configured.
	WANRTTUS map[string]int64 `json:"wanRttUs,omitempty"`
}

// History is a bounded sample ring.
type History struct {
	mu      sync.Mutex
	max     int
	samples []Sample
	dropped uint64
}

// HistoryMaxSamples bounds the ring; the API payload is roughly
// 200 bytes per sample, so 240 samples stays well under 64 KiB.
const HistoryMaxSamples = 240

// HistoryDefaultSamples is the production ring size (2 hours at a
// 30-second cadence).
const HistoryDefaultSamples = 240

func NewHistory(max int) *History {
	if max <= 0 || max > HistoryMaxSamples {
		max = HistoryDefaultSamples
	}
	return &History{max: max}
}

// Add appends a sample, dropping the oldest when the ring is full.
func (h *History) Add(s Sample) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.samples) == h.max {
		copy(h.samples, h.samples[1:])
		h.samples[h.max-1] = s
		h.dropped++
		return
	}
	h.samples = append(h.samples, s)
}

// Snapshot returns the samples oldest-first plus the dropped count.
func (h *History) Snapshot() ([]Sample, uint64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]Sample, len(h.samples))
	copy(out, h.samples)
	return out, h.dropped
}

// Len reports the current sample count.
func (h *History) Len() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.samples)
}
