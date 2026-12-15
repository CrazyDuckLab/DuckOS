package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/network"
	"github.com/CrazyDuckLab/DuckOS/internal/safeapply"
	"github.com/CrazyDuckLab/DuckOS/internal/state"
)

// EvidenceCollector is the narrow contract the Agent needs to gather
// management evidence. The production wiring uses a Linux netlink-backed
// collector; tests inject a deterministic synthetic.
type EvidenceCollector interface {
	Collect(ctx context.Context) (network.ManagementEvidence, error)
}

// AdapterFactory builds the safeapply.Adapter the NetworkService uses.
// The production factory wraps network.NewManagedRoutingAdapter; tests
// inject a synthetic that does not need Linux/root.
type AdapterFactory func(deps ManagedRoutingDeps) (safeapply.Adapter, error)

// ManagedRoutingDeps supplies the production Agent with the dependencies it
// needs to wire the real managed routing adapter. Every field is required:
// the Agent must not silently substitute defaults for any of them.
type ManagedRoutingDeps struct {
	Enrollment          network.Enrollment
	BootKernel          network.BootKernel
	Evidence            EvidenceCollector
	BootGuard           func(context.Context) error
	PrivateAgentDir     string
	NetworkStoreDir     string
	OwnerAllowByLink    map[string]bool
	RegisteredNeighbors map[string]bool
	// PPPSecretsWriter optionally wires the dialer channel. When
	// nil the managed routing adapter stays fail-closed: any
	// candidate that dials PPP is refused in preflight.
	PPPSecretsWriter network.PPPSecretsWriter
	// DNSArtifactsDir optionally wires the dedicated dnsmasq
	// configuration artifact directory. When empty the DNS channel
	// stays fail-closed: any candidate that changes the rendered
	// dnsmasq configuration is refused in preflight.
	DNSArtifactsDir string
	// DNSService optionally wires dnsmasq convergence after the
	// configuration artifact moves. Required together with
	// DNSArtifactsDir for the DNS channel to admit candidates.
	DNSService    network.DNSServiceControl
	RouterService network.RouterServiceControl
	// RouteLauncher optionally wires the scoped privileged route
	// transport that owns the general-UDP TPROXY local-route pair.
	// When nil a UDP-proxy candidate is refused fail-closed.
	RouteLauncher tproxyRouteLauncher
	// AdapterFactory is optional. When nil, NewManagedRoutingService uses
	// the production factory that calls network.NewManagedRoutingAdapter.
	AdapterFactory AdapterFactory
	// PostFirewallApply, when wired, runs after every firewall-affecting
	// apply (the re-rendered input chain carries no agent-owned rules —
	// the VXLAN underlay accepts; two-VM witness).
	PostFirewallApply func()
}

// NewManagedRoutingService is the R1.4 wiring entry point. It builds the
// real managed routing adapter on top of the second-stage gate, hooks up
// the trusted management verifier, attaches the boot guard and opens a
// durable private network journal. The returned NetworkService is ready to
// serve the API surface; the second-stage gate is run inline so a
// non-ready result is visible from the call site.
func NewManagedRoutingService(deps ManagedRoutingDeps) (*NetworkService, error) {
	if deps.BootKernel == nil {
		return nil, errors.New("managed routing requires an enrolled host kernel")
	}
	if deps.PrivateAgentDir == "" || deps.NetworkStoreDir == "" {
		return nil, errors.New("managed routing requires explicit private agent and network store directories")
	}
	if err := deps.Enrollment.Validate(); err != nil {
		return nil, fmt.Errorf("managed routing enrollment is invalid: %w", err)
	}
	authority := network.NewManagementAuthority(deps.Enrollment)
	verifyManagement := func(ctx context.Context, cfg network.Config) error {
		evidence, err := deps.Evidence.Collect(ctx)
		if err != nil {
			return fmt.Errorf("collect management evidence: %w", err)
		}
		// Merge the optional owner allow list and registered neighbor set
		// into the evidence so the verifier can recognize them.
		if deps.OwnerAllowByLink != nil {
			for i := range evidence.Links {
				evidence.Links[i].Agent = deps.OwnerAllowByLink[evidence.Links[i].Name]
			}
		}
		if deps.RegisteredNeighbors != nil {
			evidence.OwnedNeighbors = make(map[string]bool, len(deps.RegisteredNeighbors))
			for chassis, allowed := range deps.RegisteredNeighbors {
				evidence.OwnedNeighbors[chassis] = allowed
			}
		}
		return network.VerifyManagementOwnership(ctx, authority, cfg, evidence)
	}
	factory := deps.AdapterFactory
	if factory == nil {
		factory = func(d ManagedRoutingDeps) (safeapply.Adapter, error) {
			a, err := network.NewManagedRoutingAdapter(d.PrivateAgentDir, verifyManagement, d.BootGuard)
			if err != nil {
				return nil, err
			}
			// Wire the production adoption LiveLinkAdopter. The
			// netlink-backed adopter is the single source of truth
			// for the adoption boundary on a real host; tests
			// inject a deterministic synthetic through
			// deps.AdapterFactory and so the wire-up here never
			// runs for those. The default/unwired state remains
			// fail-closed: SetLiveLinkAdopter returns nil without
			// admission unless a non-nil adopter is supplied.
			if err := a.SetLiveLinkAdopter(network.NewNetlinkLiveLinkAdopter()); err != nil {
				return nil, err
			}
			// Composition seam: after every firewall-affecting apply
			// the re-rendered input chain carries no agent-owned rules;
			// the root binds the VXLAN underlay reinstall here.
			if d.PostFirewallApply != nil {
				a.SetPostFirewallApply(d.PostFirewallApply)
			}
			// Dialer channel (PPPoE / plain L2TP). The secrets
			// writer is the only optional dependency; when absent
			// the adapter refuses every PPP candidate fail-closed.
			if d.PPPSecretsWriter != nil {
				files, err := network.OpenPPPArtifacts(StandardWanPPPDir)
				if err != nil {
					return nil, fmt.Errorf("open PPP artifact directory: %w", err)
				}
				if err := a.AttachPPPRuntime(files, network.NewSystemdPPPController(), d.PPPSecretsWriter); err != nil {
					return nil, err
				}
			}
			// DNS service channel (dnsmasq configuration + convergence).
			// Both halves must be wired together; when the artifact
			// directory is configured but convergence is not, the
			// composition is refused so a Safe Apply can never swap
			// the configuration without converging the service.
			if d.DNSArtifactsDir != "" {
				if d.DNSService == nil {
					return nil, errors.New("DNS artifacts directory requires DNS service convergence")
				}
				files, err := network.OpenDNSArtifacts(d.DNSArtifactsDir)
				if err != nil {
					return nil, fmt.Errorf("open DNS artifact directory: %w", err)
				}
				if err := a.AttachDNSArtifacts(files); err != nil {
					return nil, err
				}
				if err := a.AttachDNSService(d.DNSService); err != nil {
					return nil, err
				}
				// F5: the rendered dnsmasq candidate must pass the
				// daemon's own parser before any live swap.
				if err := a.SetDNSSyntaxCheck(network.CheckDNSMasq); err != nil {
					return nil, err
				}
				// The bindability preflight refuses a candidate whose
				// service ports a foreign listener holds — before any
				// effect (live witness: a distro dnsmasq.service on :53).
				if err := a.SetDNSBindabilityCheck(network.CheckDNSMasqBindability); err != nil {
					return nil, err
				}
			}
			if d.RouterService != nil {
				if err := a.AttachRouterService(d.RouterService); err != nil {
					return nil, err
				}
			}
			if d.RouteLauncher != nil {
				if err := a.AttachRouteLauncher(d.RouteLauncher); err != nil {
					return nil, err
				}
			}
			return a, nil
		}
	}
	adapter, err := factory(deps)
	if err != nil {
		return nil, err
	}
	validate := func(raw json.RawMessage) error { _, err := network.Decode(raw); return err }
	store, err := state.OpenExisting(deps.NetworkStoreDir, validate)
	if err != nil {
		return nil, err
	}
	startupSnapshot, err := store.Snapshot()
	if err != nil {
		_ = store.Close()
		return nil, err
	}
	startupConfig, err := network.Decode(startupSnapshot.Current.Config)
	if err != nil {
		_ = store.Close()
		return nil, err
	}
	if startupConfig.XrayRouting != nil && deps.RouterService == nil {
		_ = store.Close()
		return nil, errors.New("confirmed Xray routing requires its runtime control")
	}
	controller, err := safeapply.Open(store, adapter)
	if err != nil {
		_ = store.Close()
		return nil, err
	}
	if deps.RouterService != nil && startupConfig.XrayRouting != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		err = deps.RouterService.Restore(ctx, startupConfig.XrayRouting)
		cancel()
		if err != nil {
			_ = controller.Close()
			_ = store.Close()
			return nil, err
		}
	}
	service, err := NewNetworkService(controller)
	if err != nil {
		_ = store.Close()
		return nil, err
	}
	if observer, ok := deps.RouterService.(interface {
		RouterStatus() network.RouterServiceStatus
	}); ok {
		service.routerStatus = observer.RouterStatus
	}

	if err := service.StartupVerify(context.Background(), deps.BootKernel, deps.Enrollment); err != nil {
		// Boot-kernel gate failed. Keep the service available so the API
		// surface can report the failure; the second-stage gate stays in
		// recovery_required and refuses to admit any work.
		return service, err
	}
	// Refuse to admit work when the evidence collector is empty at
	// startup. An empty snapshot at construction time means the agent
	// has not yet observed the live kernel; downstream management
	// verification would otherwise pass trivially. Fail-closed here so
	// the API surface can report recovery_required and the operator
	// can investigate before any apply is admitted.
	if err := requireNonEmptyEvidence(context.Background(), deps.Evidence); err != nil {
		service.MarkRecovery(fmt.Errorf("management evidence unavailable at startup: %w", err))
		return service, fmt.Errorf("management evidence unavailable at startup: %w", err)
	}
	// Boot guard is a synchronous check; surface its refusal directly.
	if err := deps.BootGuard(context.Background()); err != nil {
		service.MarkRecovery(fmt.Errorf("boot guard refused startup: %w", err))
		return service, fmt.Errorf("boot guard refused startup: %w", err)
	}
	// The management verifier requires a candidate config; the durable
	// "before" intent is the only one available before any apply. The
	// verifier will refuse if the live evidence disagrees. The placeholder
	// bootstrap snapshot (actor=system, reason=initialize) is exempted —
	// before any apply has occurred there is no candidate to verify; the
	// engine's SeedCurrent replaces the placeholder on the next reconcile.
	beforeRaw, err := store.Snapshot()
	if err != nil {
		service.MarkRecovery(fmt.Errorf("management verifier requires current state: %w", err))
		return service, fmt.Errorf("management verifier requires current state: %w", err)
	}
	if beforeRaw.Current.Actor == "system" && beforeRaw.Current.Reason == "initialize" {
		return service, nil
	}
	cfg, err := network.Decode(beforeRaw.Current.Config)
	if err != nil {
		service.MarkRecovery(fmt.Errorf("management verifier requires a decodable current state: %w", err))
		return service, fmt.Errorf("management verifier requires a decodable current state: %w", err)
	}
	if err := verifyManagement(context.Background(), cfg); err != nil {
		service.MarkRecovery(fmt.Errorf("management verifier refused startup: %w", err))
		return service, fmt.Errorf("management verifier refused startup: %w", err)
	}
	return service, nil
}

// requireNonEmptyEvidence confirms the evidence collector can produce a
// non-empty snapshot before any apply is admitted. An empty snapshot
// means the agent has not yet observed the live kernel; downstream
// management verification would pass trivially and admit requests
// against an unverified system.
func requireNonEmptyEvidence(ctx context.Context, collector EvidenceCollector) error {
	if collector == nil {
		return errors.New("evidence collector is not configured")
	}
	evidence, err := collector.Collect(ctx)
	if err != nil {
		return fmt.Errorf("collect management evidence: %w", err)
	}
	if len(evidence.Links) == 0 && len(evidence.MainAddresses) == 0 && len(evidence.OwnedNeighbors) == 0 {
		return errors.New("evidence snapshot is empty; live kernel not observed")
	}
	return nil
}

// ManagementEvidenceAdapter wires a network.ManagementEvidenceCollector into
// the network service so a single Collector instance is reused across calls.
// The adapter is concurrency-safe and bounded by the underlying collector.
type ManagementEvidenceAdapter struct {
	collector network.ManagementEvidenceCollector
	mu        sync.Mutex
}

func (a *ManagementEvidenceAdapter) Collect(ctx context.Context) (network.ManagementEvidence, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.collector.Collect(ctx)
}

// StandardNetworkPaths is the production layout for the Agent's private
// state. The constants are exported so tests can mirror the same
// directory shape.
const (
	StandardPrivateAgentDir = "/var/lib/duckos-agent"
	StandardNetworkStoreDir = "/var/lib/duckos-agent/network"
)

// ResolveNetworkStateDir returns the on-disk path of the private Agent's
// network journal. Callers must not assume it exists.
func ResolveNetworkStateDir() string {
	return filepath.Join(StandardPrivateAgentDir, "network")
}

// tproxyRouteLauncher adapts the concrete route launcher client to
// the adapter's transport seam.
type tproxyRouteLauncher interface {
	TProxyUp(ctx context.Context) error
	TProxyDown(ctx context.Context) error
	RouteShow(ctx context.Context, table int) (string, error)
	Available() bool
}
