package observe

import "testing"

func TestHistoryRingBoundsAndDrops(t *testing.T) {
	h := NewHistory(3)
	for i := 0; i < 5; i++ {
		h.Add(Sample{At: int64(i)})
	}
	samples, dropped := h.Snapshot()
	if len(samples) != 3 {
		t.Fatalf("ring must cap at 3, got %d", len(samples))
	}
	if samples[0].At != 2 || samples[2].At != 4 {
		t.Fatalf("ring must drop the oldest: %+v", samples)
	}
	if dropped != 2 {
		t.Fatalf("dropped counter must be visible: %d", dropped)
	}
	if h.Len() != 3 {
		t.Fatalf("len mismatch: %d", h.Len())
	}
}

func TestHistoryClampsOversizedRings(t *testing.T) {
	h := NewHistory(100000)
	for i := 0; i < HistoryMaxSamples+1; i++ {
		h.Add(Sample{At: int64(i)})
	}
	samples, dropped := h.Snapshot()
	if len(samples) != HistoryMaxSamples {
		t.Fatalf("oversized rings must clamp to the cap, got %d", len(samples))
	}
	if dropped != 1 {
		t.Fatalf("dropped counter wrong: %d", dropped)
	}
}

func TestHistorySnapshotIsACopy(t *testing.T) {
	h := NewHistory(2)
	h.Add(Sample{At: 1})
	snap, _ := h.Snapshot()
	snap[0].At = 999
	again, _ := h.Snapshot()
	if again[0].At != 1 {
		t.Fatal("snapshot must be a copy, not a live view")
	}
}
