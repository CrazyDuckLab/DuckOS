// agent/ipv6pd_ownership.go: the canonical ownership views the IPv6
// Prefix Delegation wiring consumes (CA-009). The downstream LAN list
// and the DHCPv6 uplink come from the journaled network configuration
// — never from a hardcoded interface name — and every decode or state
// failure yields an honest empty answer so the PD manager refuses to
// allocate instead of inventing downstreams.
package agent

import (
	"bytes"
	"encoding/json"

	"github.com/CrazyDuckLab/DuckOS/internal/network"
)

// LANIfacesFromConfig decodes the current journaled network
// configuration and returns the kernel names of the downstream LAN
// interfaces in journal order.
func LANIfacesFromConfig(current json.RawMessage) []string {
	cfg, ok := decodeConfig(current)
	if !ok {
		return nil
	}
	var lans []string
	for _, i := range cfg.Interfaces {
		if i.Role == "lan" && i.Name != "" {
			lans = append(lans, i.Name)
		}
	}
	return lans
}

// WANIfaceFromConfig returns the kernel name of the canonical DHCPv6
// uplink: the single WAN interface whose DHCP client requests IPv6
// ("ipv6" or "dual"). An absent or ambiguous upstream returns "" so
// the caller refuses to start the PD client instead of guessing.
func WANIfaceFromConfig(current json.RawMessage) string {
	cfg, ok := decodeConfig(current)
	if !ok {
		return ""
	}
	wan := ""
	for _, i := range cfg.Interfaces {
		if i.Role != "wan" || (i.DHCPClient != "ipv6" && i.DHCPClient != "dual") {
			continue
		}
		if wan != "" {
			return "" // ambiguous upstream: refuse rather than guess
		}
		wan = i.Name
	}
	return wan
}

func decodeConfig(current json.RawMessage) (network.Config, bool) {
	if len(current) == 0 {
		return network.Config{}, false
	}
	var cfg network.Config
	dec := json.NewDecoder(bytes.NewReader(current))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		return network.Config{}, false
	}
	return cfg, true
}
