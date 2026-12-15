// agent/transport_health.go: trusted upstream health supervision for
// the Xray router policy.
//
// The prober dials each router outbound's literal endpoint on a
// bounded interval and keeps a hysteresis-gated down set: N
// consecutive failures mark a transport down, M consecutive
// successes mark it back up. This is the trusted Agent observation
// that authorises a user-configured fallback-direct decision;
// unknown or absent health never appears in the down set, so the
// renderer's fail-closed default holds.
package agent

import (
	"context"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/xray"
)

// TransportHealth bounds.
const (
	transportProbeInterval = 30 * time.Second
	transportDialTimeout   = 5 * time.Second
	transportFailuresDown  = 3
	transportSuccessesUp   = 2
	transportMaxEndpoints  = 32
)

type transportState struct {
	failures  int
	successes int
	down      bool
}

// TransportHealth is the hysteresis-gated upstream observer.
type TransportHealth struct {
	mu        sync.Mutex
	states    map[string]*transportState
	dialer    func(ctx context.Context, address string) error
	now       func() time.Time
	lastProbe time.Time
}

// NewTransportHealth wires the production prober.
func NewTransportHealth() *TransportHealth {
	return &TransportHealth{
		states: map[string]*transportState{},
		dialer: func(ctx context.Context, address string) error {
			var d net.Dialer
			conn, err := d.DialContext(ctx, "tcp", address)
			if err != nil {
				return err
			}
			_ = conn.Close()
			return nil
		},
		now: time.Now,
	}
}

// Observe probes every endpoint of the current router intent once.
// Failures past the threshold latch the transport down; successes
// past the recovery threshold release it.
func (h *TransportHealth) Observe(ctx context.Context, intent *xray.RouterIntent) {
	if h == nil || intent == nil {
		return
	}
	endpoints := make([]string, 0, len(intent.Outbounds))
	for _, o := range intent.Outbounds {
		address := fmt.Sprintf("%s:%d", o.Address, o.Port)
		if len(endpoints) >= transportMaxEndpoints {
			break
		}
		endpoints = append(endpoints, address)
	}
	h.mu.Lock()
	h.lastProbe = h.now()
	h.mu.Unlock()
	for _, address := range endpoints {
		ctx2, cancel := context.WithTimeout(ctx, transportDialTimeout)
		err := h.dialer(ctx2, address)
		cancel()
		h.mu.Lock()
		st, ok := h.states[address]
		if !ok {
			st = &transportState{}
			h.states[address] = st
		}
		if err != nil {
			st.successes = 0
			st.failures++
			if st.failures >= transportFailuresDown {
				st.down = true
			}
		} else {
			st.failures = 0
			st.successes++
			if st.successes >= transportSuccessesUp {
				st.down = false
			}
		}
		h.mu.Unlock()
	}
}

// Down returns the trusted down set for the renderer. Absent or
// unknown transports are never reported down.
func (h *TransportHealth) Down() map[string]bool {
	if h == nil {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	out := map[string]bool{}
	for address, st := range h.states {
		if st.down {
			out[address] = true
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// Run loops the probe until the context ends.
func (h *TransportHealth) Run(ctx context.Context, intent func() *xray.RouterIntent) {
	ticker := time.NewTicker(transportProbeInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			h.Observe(ctx, intent())
		}
	}
}
