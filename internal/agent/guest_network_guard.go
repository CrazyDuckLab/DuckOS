package agent

import (
	"context"
	"errors"

	"github.com/CrazyDuckLab/DuckOS/internal/network"
	"github.com/CrazyDuckLab/DuckOS/internal/portal"
)

// GuestNetworkGuard is Agent-owned authority, never an API-supplied approval.
// Reconciliation must not intercept a management interface from a legacy or
// stale portal document. A pending/recovery network state is not authority.
func GuestNetworkGuard(service *NetworkService) func(context.Context, portal.Config) error {
	return func(ctx context.Context, guest portal.Config) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !guest.Enabled {
			return nil
		}
		if service == nil {
			return errors.New("portal: network ownership unavailable")
		}
		status, err := service.status()
		if err != nil {
			return err
		}
		if status.Startup != "ready" || status.Pending != nil {
			return errors.New("portal: network reconciliation not ready")
		}
		cfg, err := network.Decode(status.Current.Config)
		if err != nil {
			return err
		}
		return validateGuestBinding(cfg, guest)
	}
}
func validateGuestBinding(cfg network.Config, guest portal.Config) error {
	for _, link := range cfg.Interfaces {
		if link.ID != guest.InterfaceID {
			continue
		}
		if link.Name != guest.InterfaceName || link.Role != "lan" || link.Management {
			return errors.New("portal: interface is not an owned guest LAN")
		}
		if cfg.Management != nil {
			for _, rule := range cfg.Management.Rules {
				if rule.Interface == link.ID {
					return errors.New("portal: management interface cannot be intercepted")
				}
			}
		}
		return nil
	}
	return errors.New("portal: guest interface is not in the authoritative network configuration")
}
