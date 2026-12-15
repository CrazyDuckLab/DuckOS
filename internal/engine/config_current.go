package engine

import (
	"context"

	"github.com/CrazyDuckLab/DuckOS/internal/network"
)

// CurrentNetworkConfig exposes only the typed, validated network intent. The
// generic status projection remains metadata-only. Raw journal history/recovery
// data and arbitrary user metadata are never returned through this endpoint.
type CurrentNetworkConfig struct {
	Revision      string                       `json:"revision"`
	Configuration network.Config               `json:"configuration"`
	Reconciled    bool                         `json:"reconciled"`
	Startup       string                       `json:"startup"`
	Router        *network.RouterServiceStatus `json:"router,omitempty"`
}

func (c *Config) CurrentNetwork(ctx context.Context) (CurrentNetworkConfig, error) {
	n, err := c.coordinator()
	if err != nil {
		return CurrentNetworkConfig{}, err
	}
	live, err := n.Status(ctx)
	if err != nil {
		return CurrentNetworkConfig{}, err
	}
	cfg, err := network.Decode(live.Current.Config)
	if err != nil {
		return CurrentNetworkConfig{}, err
	}
	out := CurrentNetworkConfig{Revision: live.Current.ID, Configuration: cfg, Reconciled: live.Reconciled, Startup: "unavailable"}
	if live.Agent != nil {
		out.Startup = live.Agent.Startup
		out.Router = live.Agent.Router
	}
	return out, nil
}
