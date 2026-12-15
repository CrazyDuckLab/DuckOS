// api/config_intent_test.go: the desired-objects → candidate
// translation contracts.
package api

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/CrazyDuckLab/DuckOS/internal/network"
)

func intentConfig() network.Config {
	return network.Config{
		Version: 1,
		Interfaces: []network.Interface{
			{ID: "mgmt0", Name: "mgmt0", Role: "lan", Kind: "bridge", MTU: 1500, Management: true, DHCPClient: "none", Addresses: []string{"10.0.0.1/24"}},
			{ID: "lan0", Name: "lan0", Role: "lan", Kind: "bridge", MTU: 1500, DHCPClient: "none", Addresses: []string{"10.50.0.1/24"}},
			{ID: "wan0", Name: "wan0", Role: "wan", Kind: "physical", MTU: 1500, DHCPClient: "ipv4"},
		},
		DNS: network.DNS{Upstreams: []string{"9.9.9.9"}},
	}
}

func TestDecodeDhcpSubnetValidatesRangeInsidePrefix(t *testing.T) {
	obj := desiredObject{Kind: "dhcp.subnet", Desired: json.RawMessage(`{"subnet":"10.50.0.0/24","rangeStart":"10.50.0.10","rangeEnd":"10.50.0.100","leaseSeconds":3600}`)}
	applied, err := decodeDesiredObject(obj)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if applied.desired == nil || applied.desired.Start != "10.50.0.10" || applied.desired.LeaseSeconds != 3600 {
		t.Fatalf("decoded scope mismatch: %+v", applied.desired)
	}
	// A range outside the prefix is refused.
	obj.Desired = json.RawMessage(`{"subnet":"10.50.0.0/24","rangeStart":"10.60.0.10","rangeEnd":"10.50.0.100"}`)
	if _, err := decodeDesiredObject(obj); err == nil || !strings.Contains(err.Error(), "rangeStart") {
		t.Fatalf("out-of-subnet range must be refused, got %v", err)
	}
}

func TestApplyDhcpSubnetAttachesToContainingLAN(t *testing.T) {
	cfg := intentConfig()
	applied, err := decodeDesiredObject(desiredObject{Kind: "dhcp.subnet", Desired: json.RawMessage(`{"subnet":"10.50.0.0/24","rangeStart":"10.50.0.10","rangeEnd":"10.50.0.100","leaseSeconds":3600}`)})
	if err != nil {
		t.Fatal(err)
	}
	if err := applyDesiredObject(&cfg, applied); err != nil {
		t.Fatalf("apply: %v", err)
	}
	// lan0 (10.50.0.1/24) carries the scope; mgmt0 must not.
	if cfg.Interfaces[1].DHCPServer == nil || cfg.Interfaces[1].DHCPServer.Start != "10.50.0.10" {
		t.Fatalf("scope must land on lan0, got %+v", cfg.Interfaces[1].DHCPServer)
	}
	if cfg.Interfaces[0].DHCPServer != nil {
		t.Fatal("management LAN must not receive the scope")
	}
	// A scope matching no LAN is refused.
	applied, _ = decodeDesiredObject(desiredObject{Kind: "dhcp.subnet", Desired: json.RawMessage(`{"subnet":"10.77.0.0/24","rangeStart":"10.77.0.10","rangeEnd":"10.77.0.20"}`)})
	if err := applyDesiredObject(&cfg, applied); err == nil || !strings.Contains(err.Error(), "does not match any configured LAN") {
		t.Fatalf("orphan scope must be refused, got %v", err)
	}
	// Update preserves existing reservations.
	cfg.Interfaces[1].DHCPServer.Reservations = []network.Reservation{{MAC: "aa:aa:aa:aa:aa:aa", Address: "10.50.0.7", Hostname: "printer"}}
	applied, _ = decodeDesiredObject(desiredObject{Kind: "dhcp.subnet", Desired: json.RawMessage(`{"subnet":"10.50.0.0/24","rangeStart":"10.50.0.20","rangeEnd":"10.50.0.200","leaseSeconds":7200}`)})
	if err := applyDesiredObject(&cfg, applied); err != nil {
		t.Fatal(err)
	}
	if len(cfg.Interfaces[1].DHCPServer.Reservations) != 1 || cfg.Interfaces[1].DHCPServer.Start != "10.50.0.20" {
		t.Fatalf("update must keep reservations and change the pool: %+v", cfg.Interfaces[1].DHCPServer)
	}
	// Delete clears the scope.
	applied, _ = decodeDesiredObject(desiredObject{Kind: "dhcp.subnet", ID: "10.50.0.0/24", Desired: json.RawMessage(`null`)})
	if err := applyDesiredObject(&cfg, applied); err != nil {
		t.Fatal(err)
	}
	if cfg.Interfaces[1].DHCPServer != nil {
		t.Fatal("delete must clear the scope")
	}
}

func TestApplyDnsZoneUpsertsAndDeletes(t *testing.T) {
	cfg := intentConfig()
	applied, err := decodeDesiredObject(desiredObject{Kind: "dns.zone", Desired: json.RawMessage(`{"name":"nas.lan","address":"10.50.0.20"}`)})
	if err != nil {
		t.Fatal(err)
	}
	if err := applyDesiredObject(&cfg, applied); err != nil {
		t.Fatal(err)
	}
	// Update by the same name replaces, not appends.
	applied, _ = decodeDesiredObject(desiredObject{Kind: "dns.zone", Desired: json.RawMessage(`{"name":"nas.lan","address":"10.50.0.21"}`)})
	if err := applyDesiredObject(&cfg, applied); err != nil {
		t.Fatal(err)
	}
	if len(cfg.DNS.Records) != 1 || cfg.DNS.Records[0].Address != "10.50.0.21" {
		t.Fatalf("upsert semantics violated: %+v", cfg.DNS.Records)
	}
	// Delete by name.
	applied, _ = decodeDesiredObject(desiredObject{Kind: "dns.zone", ID: "nas.lan", Desired: json.RawMessage(`null`)})
	if err := applyDesiredObject(&cfg, applied); err != nil {
		t.Fatal(err)
	}
	if len(cfg.DNS.Records) != 0 {
		t.Fatal("delete must remove the record")
	}
}

func TestDecodeUnknownKindRefused(t *testing.T) {
	if _, err := decodeDesiredObject(desiredObject{Kind: "reboot.now"}); err == nil {
		t.Fatal("unknown kinds must be refused")
	}
}

func TestApplyDnsUpstreamsReplacesAndValidates(t *testing.T) {
	cfg := intentConfig()
	cfg.DNS.Upstreams = []string{"8.8.8.8"}
	applied, err := decodeDesiredObject(desiredObject{Kind: "dns.upstreams", Desired: json.RawMessage(`{"upstreams":["1.1.1.1","9.9.9.9"]}`)})
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if err := applyDesiredObject(&cfg, applied); err != nil {
		t.Fatal(err)
	}
	if len(cfg.DNS.Upstreams) != 2 || cfg.DNS.Upstreams[0] != "1.1.1.1" {
		t.Fatalf("full replacement expected, got %v", cfg.DNS.Upstreams)
	}
	// Invalid entries are refused before the candidate is composed.
	for _, bad := range []string{"not-an-ip", "0.0.0.0", "224.0.0.1", ""} {
		_, err := decodeDesiredObject(desiredObject{Kind: "dns.upstreams", Desired: json.RawMessage(`{"upstreams":["` + bad + `"]}`)})
		if err == nil {
			t.Fatalf("invalid upstream %q must be refused", bad)
		}
	}
	// Oversize list refused.
	many := `{"upstreams":[` + strings.Repeat(`"1.1.1.1",`, 17) + `]}`
	many = strings.TrimSuffix(many, ",") + `}`
	if _, err := decodeDesiredObject(desiredObject{Kind: "dns.upstreams", Desired: json.RawMessage(many)}); err == nil {
		t.Fatal("17 upstreams must exceed the bound")
	}
	// Missing desired (null) refused — clearing DNS is a network-delete path.
	if _, err := decodeDesiredObject(desiredObject{Kind: "dns.upstreams", Desired: json.RawMessage(`null`)}); err == nil {
		t.Fatal("null upstreams must be refused")
	}
}

func TestApplyDnsPolicyModes(t *testing.T) {
	cfg := intentConfig()
	applied, err := decodeDesiredObject(desiredObject{Kind: "dns.policy", Desired: json.RawMessage(`{"mode":"redirect"}`)})
	if err != nil {
		t.Fatal(err)
	}
	if err := applyDesiredObject(&cfg, applied); err != nil {
		t.Fatal(err)
	}
	if cfg.DNS.LeakProtection == nil || cfg.DNS.LeakProtection.Mode != network.LeakProtectionRedirect {
		t.Fatalf("redirect policy expected, got %+v", cfg.DNS.LeakProtection)
	}
	applied, _ = decodeDesiredObject(desiredObject{Kind: "dns.policy", Desired: json.RawMessage(`{"mode":"off"}`)})
	if err := applyDesiredObject(&cfg, applied); err != nil {
		t.Fatal(err)
	}
	if cfg.DNS.LeakProtection.Mode != network.LeakProtectionOff {
		t.Fatalf("off policy expected, got %+v", cfg.DNS.LeakProtection)
	}
	// Unknown mode refused by the model's own validation.
	if _, err := decodeDesiredObject(desiredObject{Kind: "dns.policy", Desired: json.RawMessage(`{"mode":"intercept"}`)}); err == nil {
		t.Fatal("unknown policy mode must be refused")
	}
}

// TestApplyDnsPreservesUnrelatedDomains proves a DNS intent never
// touches DHCP scopes, reservations, LAN addresses or WAN settings.
func TestApplyDnsPreservesUnrelatedDomains(t *testing.T) {
	cfg := intentConfig()
	scope, _ := decodeDesiredObject(desiredObject{Kind: "dhcp.subnet", Desired: json.RawMessage(`{"subnet":"10.50.0.0/24","rangeStart":"10.50.0.10","rangeEnd":"10.50.0.100","leaseSeconds":3600}`)})
	if err := applyDesiredObject(&cfg, scope); err != nil {
		t.Fatal(err)
	}
	before := cfg.Interfaces
	dns, _ := decodeDesiredObject(desiredObject{Kind: "dns.upstreams", Desired: json.RawMessage(`{"upstreams":["1.1.1.1"]}`)})
	pol, _ := decodeDesiredObject(desiredObject{Kind: "dns.policy", Desired: json.RawMessage(`{"mode":"off"}`)})
	zone, _ := decodeDesiredObject(desiredObject{Kind: "dns.zone", Desired: json.RawMessage(`{"name":"nas.lan","address":"10.50.0.20"}`)})
	if err := applyDesiredObject(&cfg, dns); err != nil {
		t.Fatal(err)
	}
	if err := applyDesiredObject(&cfg, pol); err != nil {
		t.Fatal(err)
	}
	if err := applyDesiredObject(&cfg, zone); err != nil {
		t.Fatal(err)
	}
	// Interfaces byte-identical: DHCP scope, addresses, WAN mode intact.
	if fmt.Sprintf("%v", cfg.Interfaces) != fmt.Sprintf("%v", before) {
		t.Fatal("a DNS intent must not mutate interface state")
	}
	if len(cfg.DNS.Records) != 1 || cfg.DNS.Records[0].Name != "nas.lan" {
		t.Fatalf("the record must persist: %+v", cfg.DNS.Records)
	}
}

func TestDecodeTrailingRejectsHostileDesired(t *testing.T) {
	// DisallowUnknownFields: an object smuggling unknown keys is refused.
	if _, err := decodeDesiredObject(desiredObject{Kind: "dns.policy", Desired: json.RawMessage(`{"mode":"off","exec":"true"}`)}); err == nil {
		t.Fatal("unknown fields must be refused")
	}
}

// TestApplyDhcpSubnetRefusesAmbiguousSelector restores the rc9-witness
// protective review (cf. 94ebc9b): a scope selector that matches more
// than one LAN is refused before any effect, never silently resolved
// to the first hit.
func TestApplyDhcpSubnetRefusesAmbiguousSelector(t *testing.T) {
	cfg := intentConfig()
	cfg.Interfaces = append(cfg.Interfaces, network.Interface{
		ID: "lan1", Name: "lan1", Role: "lan", Kind: "bridge", MTU: 1500,
		DHCPClient: "none", Addresses: []string{"10.50.0.2/24"},
	})
	applied, err := decodeDesiredObject(desiredObject{Kind: "dhcp.subnet", Desired: json.RawMessage(`{"subnet":"10.50.0.0/24","rangeStart":"10.50.0.10","rangeEnd":"10.50.0.100","leaseSeconds":3600}`)})
	if err != nil {
		t.Fatal(err)
	}
	if err := applyDesiredObject(&cfg, applied); err == nil || !strings.Contains(err.Error(), "matches multiple LANs") {
		t.Fatalf("an ambiguous selector must be refused, got %v", err)
	}
}

// TestApplyDhcpSubnetRefusesManagementLAN restores the rc9-witness
// protective review: the generic object editor cannot change the
// management LAN's DHCP scope.
func TestApplyDhcpSubnetRefusesManagementLAN(t *testing.T) {
	cfg := intentConfig()
	applied, err := decodeDesiredObject(desiredObject{Kind: "dhcp.subnet", Desired: json.RawMessage(`{"subnet":"10.0.0.0/24","rangeStart":"10.0.0.10","rangeEnd":"10.0.0.100","leaseSeconds":3600}`)})
	if err != nil {
		t.Fatal(err)
	}
	if err := applyDesiredObject(&cfg, applied); err == nil || !strings.Contains(err.Error(), "cannot change the management LAN") {
		t.Fatalf("a management-LAN scope must be refused, got %v", err)
	}
}
