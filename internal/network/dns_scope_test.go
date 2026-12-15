// dns_scope_test.go: the DNS editor's commit path (option б of
// dns-records-finding). The managed-routing adapter OWNS the DNS
// domain delta — the managed dnsmasq render guards it with the syntax
// preflight, bindability gate, converge and readiness marker — so a
// dns.zone record delta passes checkScope while main-table routes and
// management intent stay protected. The old contract refused every DNS
// delta ("static routing adapter cannot change main routes, DNS or
// management intent"), which left the DNS editor with no commit path
// at all (independent witness: REPORT finding 6, GET /api/v1/dns/zones
// 404 + the adapter refusal terminal).
package network

import (
	"encoding/json"
	"strings"
	"testing"
)

func baseWithDNS(t *testing.T) Config {
	t.Helper()
	raw := `{"version":1,"interfaces":[{"id":"eth1","name":"eth1","role":"lan","kind":"physical","mtu":1500,"addresses":["198.51.100.21/24"],"dhcpClient":"none","acceptRA":false,"management":true},{"id":"eth2","name":"eth2","role":"lan","kind":"physical","mtu":1500,"addresses":["198.51.200.21/24"],"dhcpClient":"none","acceptRA":false,"management":false}],"routes":null,"firewall":{"masquerade":null,"forwards":null,"rules":null},"dns":{"upstreams":["192.0.2.53"],"records":[{"name":"night.lan","address":"192.0.2.30"}]}}`
	var base Config
	if err := json.Unmarshal([]byte(raw), &base); err != nil {
		t.Fatalf("decode base: %v", err)
	}
	return base
}

func TestDNSRecordDeltaAdmittedByScope(t *testing.T) {
	base := baseWithDNS(t)
	// The engine round trip: marshal → decode, then the dns.zone delta.
	round, err := json.Marshal(base)
	if err != nil {
		t.Fatal(err)
	}
	next := Config{}
	if err := json.Unmarshal(round, &next); err != nil {
		t.Fatal(err)
	}
	next.DNS.Records = append(next.DNS.Records, Record{Name: "gate.lan", Address: "192.0.2.1"})
	beforeJSON, _ := json.Marshal(base)
	nextJSON, _ := json.Marshal(next)
	_, _, err = managedRoutingPair(beforeJSON, nextJSON)
	if err != nil {
		t.Fatalf("checkScope refused the dns.zone delta: %v", err)
	}
}

func TestDNSUpstreamDeltaAdmittedByScope(t *testing.T) {
	base := baseWithDNS(t)
	round, _ := json.Marshal(base)
	next := Config{}
	if err := json.Unmarshal(round, &next); err != nil {
		t.Fatal(err)
	}
	next.DNS.Upstreams = append(next.DNS.Upstreams, "198.51.100.1")
	beforeJSON, _ := json.Marshal(base)
	nextJSON, _ := json.Marshal(next)
	if _, _, err := managedRoutingPair(beforeJSON, nextJSON); err != nil {
		t.Fatalf("checkScope refused the upstream delta: %v", err)
	}
}

func TestMainRouteDeltaStillRefused(t *testing.T) {
	base := baseWithDNS(t)
	round, _ := json.Marshal(base)
	next := Config{}
	if err := json.Unmarshal(round, &next); err != nil {
		t.Fatal(err)
	}
	next.Routes = append(next.Routes, Route{ID: "rtest1", Interface: "eth1", Destination: "203.0.113.0/24", Gateway: "198.51.100.1", Metric: 100, Table: 254})
	beforeJSON, _ := json.Marshal(base)
	nextJSON, _ := json.Marshal(next)
	_, _, err := managedRoutingPair(beforeJSON, nextJSON)
	if err == nil {
		t.Fatal("checkScope admitted a main-table route delta")
	}
	if !strings.Contains(err.Error(), "cannot change main routes") {
		t.Fatalf("unexpected refusal: %v", err)
	}
}

func TestManagementIntentDeltaStillRefused(t *testing.T) {
	base := baseWithDNS(t)
	round, _ := json.Marshal(base)
	next := Config{}
	if err := json.Unmarshal(round, &next); err != nil {
		t.Fatal(err)
	}
	for i := range next.Interfaces {
		if next.Interfaces[i].ID == "eth2" {
			next.Interfaces[i].Management = true
		}
	}
	beforeJSON, _ := json.Marshal(base)
	nextJSON, _ := json.Marshal(next)
	if _, _, err := managedRoutingPair(beforeJSON, nextJSON); err == nil {
		t.Fatal("checkScope admitted a management intent delta")
	}
}
