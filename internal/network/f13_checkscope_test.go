// f13_checkscope_test.go: F-13 — the checkScope strip comparison for
// the dhcp.subnet candidate composed from the LIVE committed config
// (duck-lab-b, 943b1be). The live chain refused with "static routing
// adapter cannot change main routes, DNS or management intent".
package network

import (
	"encoding/json"
	"testing"
)

const bCommittedRaw = `{"version":1,"interfaces":[{"id":"eth1","name":"eth1","role":"lan","kind":"physical","mtu":1500,"addresses":["198.51.100.21/24"],"dhcpClient":"none","acceptRA":false,"management":true},{"id":"eth2","name":"eth2","role":"lan","kind":"physical","mtu":1500,"addresses":["198.51.200.22/24"],"dhcpClient":"none","acceptRA":false,"management":false}],"routes":null,"firewall":{"masquerade":null,"forwards":null,"rules":null},"dns":{"upstreams":null,"records":null}}`

// composedCandidate mirrors the engine's round trip: the composed
// Config marshals to JSON and the transaction decodes it back —
// Decode(marshal(Decode(committed))) then the dhcp.subnet delta.
func TestF13CheckScopeOnComposedScope(t *testing.T) {
	base := Config{}
	if err := json.Unmarshal([]byte(bCommittedRaw), &base); err != nil {
		t.Fatalf("decode committed: %v", err)
	}
	// The engine round trip: marshal → decode.
	round, marshalErr := json.Marshal(base)
	if marshalErr != nil {
		t.Fatal(marshalErr)
	}
	composed := Config{}
	if err := json.Unmarshal(round, &composed); err != nil {
		t.Fatal(err)
	}
	// Apply the dhcp.subnet delta exactly as the API's
	// applyDesiredObject does: attach the DHCP server to eth2.
	for i := range composed.Interfaces {
		if composed.Interfaces[i].ID == "eth2" {
			composed.Interfaces[i].DHCPServer = &DHCPServer{
				Start:        "198.51.200.129",
				End:          "198.51.200.190",
				LeaseSeconds: 3600,
			}
		}
	}
	beforeJSON, _ := json.Marshal(base)
	nextJSON, _ := json.Marshal(composed)
	_, _, err := managedRoutingPair(beforeJSON, nextJSON)
	if err != nil {
		t.Fatalf("checkScope refused the scope candidate: %v", err)
	}
}
