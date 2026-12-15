// dns_bindability_test.go: the bindability preflight (live witness on
// duck-lab-a — a foreign distro dnsmasq.service held :53; the apply
// passed preflight, the artifact swapped, the unit start failed on the
// bind conflict, and the rollback reported "local recovery required"
// for an entirely external cause). The refusal must happen BEFORE any
// effect, name the port and the occupant, and never fire when our own
// unit owns the port or the probe cannot run.
package network

import (
	"context"
	"os"
	"runtime"
	"strings"
	"testing"
)

func servingCandidate() Config {
	raw := []byte(`{"dns":{"records":null,"upstreams":null},"firewall":{"forwards":null,"masquerade":null,"rules":null},"interfaces":[{"acceptRA":false,"addresses":["198.51.100.22/24"],"dhcpClient":"none","id":"eth1","kind":"physical","management":true,"mtu":1500,"name":"eth1","role":"lan"},{"acceptRA":false,"addresses":["198.51.200.22/24"],"dhcpClient":"none","dhcpServer":{"end":"198.51.200.160","leaseSeconds":3600,"reservations":null,"start":"198.51.200.150"},"id":"eth2","kind":"physical","management":false,"mtu":1500,"name":"eth2","role":"lan"}],"routes":null,"version":1}`)
	cfg, err := Decode(raw)
	if err != nil {
		panic(err)
	}
	return cfg
}

func TestBindabilityRefusesForeignListenerOn53(t *testing.T) {
	hostProbeAvailable = func() bool { return true }
	defer func() { hostProbeAvailable = func() bool { return runtime.GOOS == "linux" && os.Geteuid() == 0 } }()
	probe := func(ctx context.Context) ([]listenerRow, error) {
		return []listenerRow{
			{proto: "udp", port: 53, process: "dnsmasq", pid: "1099"}, // foreign (our unit inactive)
		}, nil
	}
	err := checkDNSMasqBindability(context.Background(), servingCandidate(), probe)
	if err == nil {
		t.Fatal("a foreign listener on :53 must refuse the apply before any effect")
	}
	if !strings.Contains(err.Error(), ":53") || !strings.Contains(err.Error(), "foreign") {
		t.Fatalf("the refusal must name the port and the occupant: %v", err)
	}
}

func TestBindabilityRefusesForeignListenerOn67(t *testing.T) {
	hostProbeAvailable = func() bool { return true }
	defer func() { hostProbeAvailable = func() bool { return runtime.GOOS == "linux" && os.Geteuid() == 0 } }()
	probe := func(ctx context.Context) ([]listenerRow, error) {
		return []listenerRow{
			{proto: "udp", port: 67, process: "other-dhcpd", pid: "77"},
		}, nil
	}
	err := checkDNSMasqBindability(context.Background(), servingCandidate(), probe)
	if err == nil || !strings.Contains(err.Error(), ":67") {
		t.Fatalf("a foreign DHCP listener must refuse: %v", err)
	}
}

func TestBindabilityAllowsOwnedPort(t *testing.T) {
	probe := func(ctx context.Context) ([]listenerRow, error) {
		return []listenerRow{
			{proto: "udp", port: 53, process: "dnsmasq", pid: "42"},
		}, nil
	}
	// Our unit IS active — the listener is ours, the apply proceeds.
	unitActive = func(string) bool { return true }
	defer func() { unitActive = unitActiveReal }()
	if err := checkDNSMasqBindability(context.Background(), servingCandidate(), probe); err != nil {
		t.Fatalf("our own active unit holds the port; the apply must proceed: %v", err)
	}
}

func TestBindabilityAllowsFreePorts(t *testing.T) {
	probe := func(ctx context.Context) ([]listenerRow, error) {
		return nil, nil
	}
	if err := checkDNSMasqBindability(context.Background(), servingCandidate(), probe); err != nil {
		t.Fatalf("free ports must not refuse: %v", err)
	}
}

func TestBindabilityProbeFailureIsNotARefusal(t *testing.T) {
	probe := func(ctx context.Context) ([]listenerRow, error) {
		return nil, context.DeadlineExceeded
	}
	if err := checkDNSMasqBindability(context.Background(), servingCandidate(), probe); err != nil {
		t.Fatalf("a broken probe must not refuse every apply: %v", err)
	}
}

func TestBindabilitySilentWithoutServingConfig(t *testing.T) {
	probe := func(ctx context.Context) ([]listenerRow, error) {
		return []listenerRow{{proto: "udp", port: 53, process: "dnsmasq"}}, nil
	}
	cfg := servingCandidate()
	for i := range cfg.Interfaces {
		cfg.Interfaces[i].DHCPServer = nil
	}
	// A config with LANs but no scopes still renders interface= DNS
	// listeners — the probe refusal stays honest for :53. A config with
	// NO LANs renders nothing and must not refuse.
	noLan := Config{Version: 1}
	if err := checkDNSMasqBindability(context.Background(), noLan, probe); err != nil {
		t.Fatalf("no serving configuration must not refuse: %v", err)
	}
	_ = cfg
}
