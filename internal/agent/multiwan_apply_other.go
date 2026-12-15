//go:build !linux

package agent

import (
	"context"
	"errors"

	"github.com/CrazyDuckLab/DuckOS/internal/multiwan"
	"github.com/CrazyDuckLab/DuckOS/internal/routelaunch"
)

// MultiWANRouteApplier refuses to program routes on non-Linux hosts.
// The Launcher field mirrors the Linux shape so the neutral
// composition root compiles; it is never consulted because Apply
// refuses first.
type MultiWANRouteApplier struct {
	Launcher *routelaunch.Client
}

// ErrTableUnowned is returned when a group does not declare a private
// routing table.
var ErrTableUnowned = errors.New("multiwan: group does not declare a private routing table")

func (a MultiWANRouteApplier) Apply(ctx context.Context, g multiwan.Group, sel multiwan.Selection) error {
	return errors.New("multiwan: route programming requires Linux")
}
