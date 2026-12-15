// ipv6pd_ownership_test.go: the CA-009 ownership views — downstream
// LANs and the DHCPv6 uplink are derived from the journaled network
// configuration, ambiguity and decode failures refuse honestly, and
// the lease lifecycle hands plan changes to the durable-transaction
// composer exactly when the plan changes.
package agent

import (
	"encoding/json"
	"net"
	"testing"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/dhcpv6"
	"github.com/CrazyDuckLab/DuckOS/internal/ipv6pd"
)

func ownershipConfigJSON(t *testing.T) json.RawMessage {
	t.Helper()
	cfg := map[string]any{
		"version": 1,
		"interfaces": []map[string]any{
			{"id": "wan-up", "name": "wan0", "role": "wan", "kind": "ethernet", "dhcpClient": "dual", "mtu": 1500},
			{"id": "wan-lte", "name": "wwan0", "role": "wan", "kind": "ethernet", "dhcpClient": "ipv6", "mtu": 1500},
			{"id": "lan-a", "name": "lan0", "role": "lan", "kind": "bridge", "mtu": 1500},
			{"id": "mgmt", "name": "mgmt0", "role": "lan", "kind": "bridge", "mtu": 1500},
		},
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestLANIfacesFromConfig(t *testing.T) {
	got := LANIfacesFromConfig(ownershipConfigJSON(t))
	want := []string{"lan0", "mgmt0"}
	if len(got) != len(want) {
		t.Fatalf("lan ifaces %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("lan ifaces %v, want %v", got, want)
		}
	}
	if LANIfacesFromConfig(nil) != nil {
		t.Fatal("an empty configuration must yield no downstreams")
	}
	if LANIfacesFromConfig(json.RawMessage(`{not json}`)) != nil {
		t.Fatal("an undecodable configuration must yield no downstreams")
	}
}

func TestWANIfaceFromConfig(t *testing.T) {
	// Two DHCPv6-capable WANs: ambiguous — refuse rather than guess.
	if got := WANIfaceFromConfig(ownershipConfigJSON(t)); got != "" {
		t.Fatalf("an ambiguous uplink must refuse, got %q", got)
	}
	single := json.RawMessage(`{"version":1,"interfaces":[{"id":"wan-up","name":"wan0","role":"wan","kind":"ethernet","dhcpClient":"dual","mtu":1500},{"id":"lan-a","name":"lan0","role":"lan","kind":"bridge","mtu":1500}]}`)
	if got := WANIfaceFromConfig(single); got != "wan0" {
		t.Fatalf("uplink %q, want wan0", got)
	}
	// A WAN without IPv6 DHCP is not an uplink.
	ipv4Only := json.RawMessage(`{"version":1,"interfaces":[{"id":"wan-up","name":"wan0","role":"wan","kind":"ethernet","dhcpClient":"ipv4","mtu":1500}]}`)
	if got := WANIfaceFromConfig(ipv4Only); got != "" {
		t.Fatalf("an ipv4-only WAN is not a PD uplink, got %q", got)
	}
	if WANIfaceFromConfig(nil) != "" {
		t.Fatal("an empty configuration must yield no uplink")
	}
}

func TestPlanChangeFiresOnChangeAndWithdrawal(t *testing.T) {
	mgr := ipv6pd.NewManager(t.TempDir(), "", []string{"lan0"}, nil)
	svc := NewIpv6pdService("wan0", mgr, 64)
	var phases []string
	svc.OnPlanChange = func(st ipv6pd.State) { phases = append(phases, st.Phase) }

	// A delegated lease whose shape changes the plan fires once.
	prefix := net.IPNet{IP: net.ParseIP("2001:db8::").To16(), Mask: net.CIDRMask(48, 128)}
	svc.onLease(dhcpv6.Lease{BoundAt: time.Now(), Prefixes: []net.IPNet{prefix}})
	if len(phases) != 1 || phases[0] != "delegated" {
		t.Fatalf("plan changes %v, want one delegated", phases)
	}
	// The same delegation renewing must not churn the pipeline.
	svc.onLease(dhcpv6.Lease{BoundAt: time.Now(), Prefixes: []net.IPNet{prefix}})
	if len(phases) != 1 {
		t.Fatalf("a stable lease must not fire plan changes, got %v", phases)
	}
	// Expiry withdraws and hands the withdrawn state to the composer.
	svc.onExpiry()
	if len(phases) != 2 || phases[1] != "withdrawn" {
		t.Fatalf("plan changes %v, want the withdrawal", phases)
	}
}
