//go:build !linux

// unsupported_other.go: honest unsupported stubs for the Linux-only
// seams the neutral composition root references. Every stub refuses
// (or returns empty truth); none fabricates an observation. The
// callers already guard on runtime.GOOS before use, so these bodies
// are compile-time surface and honest fallback.
package main

import (
	"context"
	"errors"

	"github.com/CrazyDuckLab/DuckOS/internal/model"
	"github.com/CrazyDuckLab/DuckOS/internal/observe"
)

// overviewObserver mirrors the Linux sampler's observation seam.
type overviewObserver interface {
	Overview(context.Context) (model.Overview, error)
}

// linuxHistorySampler returns a sampler that refuses honestly: the
// kernel interface counters and proc reads it is built from are
// Linux-only.
func linuxHistorySampler(overviewObserver, func() map[string]int64) func(context.Context) (observe.Sample, error) {
	return func(context.Context) (observe.Sample, error) {
		return observe.Sample{}, errors.New("history sampling requires Linux")
	}
}

// ipRawExec refuses honestly: live `ip -j` probes are Linux-only.
// The neutral caller checks runtime.GOOS before reaching this path.
func ipRawExec(context.Context, ...string) ([]byte, error) {
	return nil, errors.New("ip exec requires Linux")
}
