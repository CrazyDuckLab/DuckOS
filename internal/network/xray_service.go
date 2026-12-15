package network

import (
	"context"
	"errors"

	"github.com/CrazyDuckLab/DuckOS/internal/xray"
)

// RouterServiceControl is supplied by the Agent composition root. Its runtime
// changes are inside the existing durable network Safe Apply, never standalone
// profile CRUD or an optimistic UI apply. An absent control refuses the feature.
type RouterServiceControl interface {
	Preflight(context.Context, *xray.RouterIntent, *xray.RouterIntent) error
	Apply(context.Context, *xray.RouterIntent) error
	Verify(context.Context, *xray.RouterIntent) error
	Restore(context.Context, *xray.RouterIntent) error
}

func (a *ManagedRoutingAdapter) AttachRouterService(control RouterServiceControl) error {
	if control == nil {
		return errors.New("Xray router runtime control is required")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.routerService = control
	return nil
}

// RouterServiceStatus separates configured intent from process observation.
// Active is not a claim that an upstream or end-to-end traffic was verified.
type RouterServiceStatus struct {
	Available                  bool `json:"available"`
	Configured                 bool `json:"configured"`
	RuntimeActive              bool `json:"runtimeActive"`
	ClientCount                int  `json:"clientCount"`
	GeneralUDPAvailable        bool `json:"generalUdpAvailable"`
	AutomaticFallbackAvailable bool `json:"automaticFallbackAvailable"`
}
