package network

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	serviceunit "github.com/CrazyDuckLab/DuckOS/packaging/systemd"
)

// fakeDNSServiceHost builds a DNSServiceHost whose unit file always
// matches the installed build and whose systemctl surface is the
// captured mutation log. enabled controls the reported UnitFileState.
func fakeDNSServiceHost(active, enabled bool) (*DNSServiceHost, *[]string) {
	mutations := &[]string{}
	h := &DNSServiceHost{readUnit: func() ([]byte, error) { return []byte(serviceunit.DNSMasq()), nil }}
	h.run = func(ctx context.Context, args []string) ([]byte, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if len(args) == 6 && args[2] == "--all" && args[3] == "show" && args[4] == dnsUnitName {
			obs := strings.ReplaceAll(dnsObservation(active), "UnitFileState=disabled", "UnitFileState=disabled")
			if enabled {
				obs = strings.ReplaceAll(obs, "UnitFileState=disabled", "UnitFileState=enabled")
			}
			return []byte(obs), nil
		}
		if len(args) != 4 || args[0] != "--no-pager" || args[1] != "--no-ask-password" || args[3] != dnsUnitName {
			return nil, errors.New("unexpected command shape")
		}
		switch args[2] {
		case "start":
			active = true
		case "stop":
			active = false
		case "enable":
			enabled = true
		case "disable":
			enabled = false
		default:
			return nil, errors.New("unexpected mutation")
		}
		*mutations = append(*mutations, args[2])
		return nil, nil
	}
	return h, mutations
}

func TestDNSServiceConvergerBouncesActiveService(t *testing.T) {
	h, mutations := fakeDNSServiceHost(true, true)
	c := NewDNSServiceConverger(h)
	if err := c.RestartAfterConfigSwap(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(*mutations, []string{"stop", "start"}) {
		t.Fatalf("active service must bounce, got %v", *mutations)
	}
}

func TestDNSServiceConvergerStartsEnabledInactiveService(t *testing.T) {
	h, mutations := fakeDNSServiceHost(false, true)
	c := NewDNSServiceConverger(h)
	if err := c.RestartAfterConfigSwap(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(*mutations, []string{"start"}) {
		t.Fatalf("enabled inactive service must start, got %v", *mutations)
	}
}

// TestDNSServiceConvergerActivatesDisabledUnit: the confirmed apply
// that introduces the serving configuration owns the enablement — the
// installer deliberately leaves duck-dnsmasq disabled (a fresh install
// carries no serving configuration), so the activation half rides the
// transaction (enable, then start).
func TestDNSServiceConvergerActivatesDisabledUnit(t *testing.T) {
	h, mutations := fakeDNSServiceHost(false, false)
	c := NewDNSServiceConverger(h)
	if err := c.RestartAfterConfigSwap(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(*mutations, []string{"enable", "start"}) {
		t.Fatalf("disabled unit must enable+start when the candidate serves, got %v", *mutations)
	}
}

// TestDNSServiceConvergerDeactivatesWhenCandidateHasNoListeners: the
// candidate removed every listener — the unit stops and disables so the
// boot state matches the committed "no DNS/DHCP service".
func TestDNSServiceConvergerDeactivatesWhenCandidateHasNoListeners(t *testing.T) {
	h, mutations := fakeDNSServiceHost(true, true)
	c := NewDNSServiceConverger(h)
	if err := c.RestartAfterConfigSwap(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(*mutations, []string{"stop", "disable"}) {
		t.Fatalf("serving unit must stop+disable when the candidate has no listeners, got %v", *mutations)
	}
}

func TestDNSServiceConvergerLeavesDisabledServiceStoppedWhenNotServing(t *testing.T) {
	h, mutations := fakeDNSServiceHost(false, false)
	c := NewDNSServiceConverger(h)
	if err := c.RestartAfterConfigSwap(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	if len(*mutations) != 0 {
		t.Fatalf("disabled inactive service with no listeners must stay stopped, got %v", *mutations)
	}
}

// TestDNSServiceConvergerRestoreConvergesToBeforeServing: the undo path
// converges to the BEFORE plan's serving state — a rollback of a
// scope-creating apply re-activates the prior serving configuration.
func TestDNSServiceConvergerRestoreConvergesToBeforeServing(t *testing.T) {
	h, mutations := fakeDNSServiceHost(false, false)
	c := NewDNSServiceConverger(h)
	if err := c.RestartAfterConfigSwap(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(*mutations, []string{"enable", "start"}) {
		t.Fatalf("restore to a serving before-state must enable+start, got %v", *mutations)
	}
}

func TestDNSServiceConvergerReportsCaptureFailure(t *testing.T) {
	h, _ := fakeDNSServiceHost(false, true)
	h.readUnit = func() ([]byte, error) { return []byte("garbage"), nil }
	c := NewDNSServiceConverger(h)
	if err := c.RestartAfterConfigSwap(context.Background(), true); err == nil {
		t.Fatal("converger claimed success without a valid capture")
	}
	var nilConverger *DNSServiceConverger
	if err := nilConverger.RestartAfterConfigSwap(context.Background(), true); err == nil {
		t.Fatal("nil converger must fail closed")
	}
}
