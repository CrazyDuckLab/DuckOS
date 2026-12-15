package main

import (
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"math"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/agent"
	"github.com/CrazyDuckLab/DuckOS/internal/backup"
	"github.com/CrazyDuckLab/DuckOS/internal/brportlaunch"
	"github.com/CrazyDuckLab/DuckOS/internal/cellular"
	"github.com/CrazyDuckLab/DuckOS/internal/center"
	"github.com/CrazyDuckLab/DuckOS/internal/chaos"
	"github.com/CrazyDuckLab/DuckOS/internal/diagjob"
	"github.com/CrazyDuckLab/DuckOS/internal/firstrun"
	"github.com/CrazyDuckLab/DuckOS/internal/frr"
	"github.com/CrazyDuckLab/DuckOS/internal/hostapd"
	"github.com/CrazyDuckLab/DuckOS/internal/identity"
	"github.com/CrazyDuckLab/DuckOS/internal/ipv6pd"
	"github.com/CrazyDuckLab/DuckOS/internal/lifecycle"
	"github.com/CrazyDuckLab/DuckOS/internal/model"
	"github.com/CrazyDuckLab/DuckOS/internal/multiwan"
	"github.com/CrazyDuckLab/DuckOS/internal/network"
	"github.com/CrazyDuckLab/DuckOS/internal/nftlaunch"
	"github.com/CrazyDuckLab/DuckOS/internal/nodestate"
	"github.com/CrazyDuckLab/DuckOS/internal/objectlisters"
	"github.com/CrazyDuckLab/DuckOS/internal/observe"
	"github.com/CrazyDuckLab/DuckOS/internal/persist"
	"github.com/CrazyDuckLab/DuckOS/internal/qos"
	"github.com/CrazyDuckLab/DuckOS/internal/routelaunch"
	"github.com/CrazyDuckLab/DuckOS/internal/speedlab"
	"github.com/CrazyDuckLab/DuckOS/internal/state"
	"github.com/CrazyDuckLab/DuckOS/internal/subscription"
	"github.com/CrazyDuckLab/DuckOS/internal/tclaunch"
	"github.com/CrazyDuckLab/DuckOS/internal/upgrade"
	"github.com/CrazyDuckLab/DuckOS/internal/upnp"
	"github.com/CrazyDuckLab/DuckOS/internal/upnp/frontend"
	"github.com/CrazyDuckLab/DuckOS/internal/ups"
	"github.com/CrazyDuckLab/DuckOS/internal/vault"
	"github.com/CrazyDuckLab/DuckOS/internal/vxlan"
	"github.com/CrazyDuckLab/DuckOS/internal/wake"
	"github.com/CrazyDuckLab/DuckOS/internal/wireguard"
	"github.com/CrazyDuckLab/DuckOS/internal/xnode"
	"github.com/CrazyDuckLab/DuckOS/internal/xray"
	"github.com/CrazyDuckLab/DuckOS/internal/ztp"
	"github.com/CrazyDuckLab/DuckOS/pkg/brand"
	"github.com/CrazyDuckLab/DuckOS/pkg/buildinfo"
)

func main() {
	socket := flag.String("socket", "/run/duckos-agent/agent.sock", "Privileged Agent Unix socket")
	flagDhcpLeaseFile := flag.String("dhcp-lease-file", "/var/lib/duckos-dnsmasq/leases", "dnsmasq lease file read for /api/v1/dhcp/leases observation (managed duck-dnsmasq lease path)")
	allowedUID := flag.Int64("allowed-uid", -1, "Required exact API user UID from Linux SO_PEERCRED")
	environment := flag.String("environment", "test", "dev, test or production")
	agentAssertionKeyFile := flag.String("agent-assertion-key-file", "/etc/duckos/agent-assertion.key", "Private HMAC key used to verify API-to-Agent principal assertions")
	ztpKeyFile := flag.String("ztp-key-file", "/etc/duckos/ztp.key", "Production ZTP HMAC key file (0600 mode, required to enable the ZTP service)")
	ztpJournalDir := flag.String("ztp-journal-dir", "/var/lib/duckos-agent/ztp", "Durable ZTP redemption journal directory")
	wgCatalogDir := flag.String("wireguard-catalog-dir", "/var/lib/duckos-agent/wireguard", "WireGuard durable catalog directory (Agent owns writes)")
	wgConfigDir := flag.String("wireguard-config-dir", "/etc/wireguard", "WireGuard persisted-config directory (root-owned, 0700)")
	acmeDeployRoot := flag.String("acme-deploy-root", "", "private 0700 directory issued certificates are deployed to")
	vaultDir := flag.String("vault-dir", agent.StandardVaultPath+"/records", "Protected Agent secret records")
	vaultMasterFile := flag.String("vault-master-file", agent.StandardVaultMasterPath, "Private vault master key file")
	xrayCatalogDir := flag.String("xray-catalog-dir", "/var/lib/duckos-agent/xray", "Xray durable catalog directory (Agent owns writes)")
	nodeControlListen := flag.String("node-control-listen", "", "NODE ROLE: HTTPS control listener address (disabled unless set)")
	nodeControlCert := flag.String("node-control-cert", "", "NODE ROLE: TLS certificate PEM (required when the listener is set)")
	nodeControlKey := flag.String("node-control-key", "", "NODE ROLE: TLS key PEM (required when the listener is set)")
	speedlabCatalogDir := flag.String("speedlab-catalog-dir", "/var/lib/duckos-agent/speedlab", "Speed Lab durable catalog directory (Agent owns writes)")
	speedlabAllowHosts := flag.String("speedlab-allow-hosts", "", "Comma-separated allow-list of hosts the Speed Lab collector may dial; empty refuses every probe (safe default).")
	frrPathspace := flag.String("frr-pathspace", "duckos", "FRR pathspace used by the DuckOS managed FRR runtime")
	frrNetNS := flag.String("frr-netns", "", "Optional Linux netns for the DuckOS managed FRR runtime; empty means host netns")
	frrStateDir := flag.String("frr-state-dir", "/var/lib/duckos-agent/frr", "Durable FRR desired configuration")
	qosStateDir := flag.String("qos-state-dir", "/var/lib/duckos-agent/qos", "Durable QoS ownership and recovery journal")
	backupJournalDir := flag.String("backup-journal-dir", "", "Backup restore journal directory (DV08 production-path); empty disables the restore IPC route")
	backupRoot := flag.String("backup-root", "/var/lib/duckos/backups", "Trusted backup payload root for restore operations")
	restoreLiveRoot := flag.String("restore-live-root", "/var/lib/duckos/config", "Trusted live configuration root for restore operations")
	restoreSocket := flag.String("restore-socket", "/run/duckos-restore/restore.sock", "Authenticated local restore service socket")
	upgradeStoreDir := flag.String("upgrade-store-dir", "", "Upgrade release store directory (DV07 production-path); empty disables signed-update activation")
	upgradeKeysFile := flag.String("upgrade-keys-file", "", "JSON file with ed25519 public keys (hex) accepted for signed updates; empty disables signature verification")
	updaterSocket := flag.String("updater-socket", "/run/duckos-updater/updater.sock", "Local authenticated updater supervisor socket")
	version := flag.Bool("version", false, "Print build metadata and exit")
	banner := flag.Bool("banner", false, "Print the DuckOS text mark and build metadata")
	recoverNetwork := flag.Bool("recover-network-artifacts", false, "Recover existing network artifacts before networkd starts; does not apply live networking")
	flag.Parse()
	if *banner {
		fmt.Println(brand.Mark + "\n" + buildinfo.String())
		return
	}
	if *version {
		fmt.Println(buildinfo.String())
		return
	}
	if runtime.GOOS != "linux" {
		log.Fatal("Duck Agent requires Linux; host values are not simulated")
	}
	if os.Geteuid() != 0 {
		log.Fatal("Duck Agent must run as the systemd privileged service")
	}
	if *recoverNetwork {
		if flag.NArg() != 0 {
			log.Fatal("network artifact recovery does not accept positional arguments")
		}
		if err := recoverNetworkArtifacts(); err != nil {
			log.Fatalf("network artifact recovery blocked: %v", err)
		}
		log.Print("network artifacts verified for startup; pending transactions still require runtime recovery")
		return
	}
	if flag.NArg() != 0 || *allowedUID < 1 || *allowedUID > math.MaxUint32 || !model.ValidEnvironment(*environment) {
		log.Fatal("an explicit non-root --allowed-uid and valid --environment are required")
	}
	// Bootstrap the shared IPC layout under /run/duckos-agent.
	// The Agent is the canonical owner of /run/duckos-agent
	// (RuntimeDirectory=duckos-agent on duck-agent.service is the
	// ONLY declaration; the launchers wait on this unit and bind
	// their sockets into the already-created dir). The wg-launcher
	// needs /run/duckos-agent/secret to exist BEFORE systemd's
	// namespace setup runs (ReadWritePaths= requires the path to
	// exist at namespace setup time, not at first write). The
	// frr-launcher.sock is a socket the launcher creates itself
	// (listenUnix), so no bootstrap is needed for it. Mode 0750
	// root:duckos matches the parent.
	if err := agent.BootstrapRuntimeLayout(); err != nil {
		log.Fatalf("bootstrap /run/duckos-agent IPC layout: %v", err)
	}
	listener, err := agent.Listen(*socket, uint32(*allowedUID))
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("%s; environment=%s; Agent local IPC ready", buildinfo.String(), *environment)
	collector := &observe.Collector{Environment: *environment, ReadManagedNFT: nftlaunch.NewClient().ListRulesetJSON}
	handler := agent.NewHandler(collector)
	handler.EnableDoctor(agent.NewDoctorHost(*environment, ""))
	handler.EnableTopology(agent.NewTopologyHost())
	readinessStore := chaos.NewReadinessStore()
	readinessRec := chaos.NewReadinessRecorder(readinessStore)
	chaos.RegisterDefaultProbes(readinessRec)
	if err := readinessRec.Run(context.Background()); err != nil {
		log.Printf("readiness recorder failed: %v", err)
	}
	handler.EnableReadiness(agent.NewReadinessHost(readinessRec))
	handler.EnableProvenance(agent.NewProvenanceHost(lifecycle.NewGraph()))
	handler.EnableLinuxObjects(agent.NewProductionLinuxObjectsHostWithPathspace(*frrPathspace))
	firstRunPath := agent.StandardPrivateAgentDir + "/firstrun.json"
	handler.EnableFirstRun(agent.NewFirstRunHost(firstrun.NewStore(firstRunPath)))
	diagHost := agent.NewDiagJobHost(nil)
	handler.EnableDiagJobs(diagHost)
	if *upgradeStoreDir != "" || *upgradeKeysFile != "" {
		log.Fatal("release store and signing keys belong to duck-updater, not duck-agent")
	}
	handler.EnableUpgrade(agent.NewUpdaterProxy(*updaterSocket))
	// The backup catalog lists the durable envelopes the export
	// surface writes into the same store — the G17 read answers
	// honestly from disk instead of the not-configured stub.
	handler.EnableBackup(agent.NewBackupHost(&agent.BackupCatalogObserver{Dir: *backupRoot}))
	assertionKey, assertionKeyErr := loadPrivateText(*agentAssertionKeyFile)
	var networkAccess identityAccess
	if assertionKeyErr != nil {
		log.Printf("agent assertion key is not available for privileged network services: %v", assertionKeyErr)
	} else {
		networkAccess = identity.ForwardedAccess{Secret: assertionKey}
	}
	// CA-004: upgrade mutations re-authorize the forwarded operator
	// identity against ManageUpdates at this boundary; a nil access
	// (no assertion key) keeps the mutation surface fail-closed.
	handler.EnableUpgradeAccess(networkAccess)
	// DV08 production-path: the restore executor
	// is wired when --backup-journal-dir is set.
	// A nil host (no journal dir) means the public
	// /api/v1/backup/restore route returns 503,
	// never a fake 200.
	if *backupJournalDir != "" || *backupRoot != "/var/lib/duckos/backups" || *restoreLiveRoot != "/var/lib/duckos/config" {
		log.Fatal("restore roots and journal are owned by the separate restore service")
	}
	handler.EnableBackupRestore(agent.NewRestoreProxy(*restoreSocket))
	if ztpHost, err := enableZTPService(*ztpKeyFile, *ztpJournalDir); err == nil {
		handler.EnableZTP(ztpHost)
		log.Print("ztp service is enabled; issuance/redeem will be admitted through the loopback")
	} else {
		log.Printf("ztp service is not enabled: %v", err)
	}
	vaultStore, vaultErr := agent.OpenVault(context.Background(), agent.VaultDeps{Path: *vaultDir, MasterFile: *vaultMasterFile})
	if vaultErr != nil {
		log.Print("protected vault is unavailable; WireGuard mutations are disabled")
	} else {
		defer vaultStore.Close()
		vaultAPI := &vault.API{Source: vaultStore, Access: networkAccess, Prefix: "/vault/v1/"}
		handler.EnableVault(agent.NewVaultHost(vaultAPI, networkAccess))
		log.Print("vault service is enabled; Owner-only secret Put/List/Revoke will be admitted through the loopback")
	}
	if wgHost, err := enableWireguardService(*wgCatalogDir, *wgConfigDir, networkAccess, vaultStore); err == nil {
		handler.EnableWireguard(wgHost)
		log.Print("wireguard service is enabled; server/peer CRUD + export will be admitted through the loopback")
	} else {
		log.Printf("wireguard service is not enabled: %v", err)
	}
	var routerService network.RouterServiceControl
	if xrayHost, err := enableXrayService(*xrayCatalogDir, networkAccess, vaultStore, *nodeControlListen, *nodeControlCert, *nodeControlKey); err == nil {
		handler.EnableXray(xrayHost)
		if control, err := agent.NewRouterProxyControl(xrayHost.Runtime, xrayHost.Catalog, routerSecrets(vaultStore)); err == nil {
			// Trusted upstream health supervision authorises the
			// user-configured fallback-direct decision; without it
			// the renderer stays fail-closed.
			health := agent.NewTransportHealth()
			control.AttachTransportHealth(health)
			go health.Run(context.Background(), func() *xray.RouterIntent {
				return control.Intent()
			})
			if xrayHost.Policies != nil {
				control.AttachPolicies(xrayHost.Policies)
				log.Print("xray policy studio rules are composed into the router runtime")
			}
			routerService = control
		} else {
			log.Print("Xray router control unavailable")
		}
		log.Print("xray service is enabled; server/user/subscription CRUD will be admitted through the loopback")
	} else {
		log.Printf("xray service is not enabled: %v", err)
	}
	// Speed Lab: bounded Linux collector for latency / HTTP /
	// throughput probes. The collector refuses every probe
	// unless the runtimeConfig carry an explicit allowed-host
	// list (the safe default). The Manager is goroutine-safe;
	// the Host runs only on linux.
	if slHost, slErr := enableSpeedLabService(*speedlabCatalogDir, *speedlabAllowHosts, networkAccess); slErr == nil {
		handler.EnableSpeedLab(slHost)
		log.Print("speedlab service is enabled; probe Start/Status/Cancel/List will be admitted through the loopback")
	} else {
		log.Printf("speedlab service is not enabled: %v", slErr)
	}
	if upnpHost, upnpErr := enableUPnPService(networkAccess); upnpErr == nil {
		handler.EnableUPnP(upnpHost)
		log.Print("upnp service is enabled; state/networks/mappings will be admitted through the loopback")
	} else {
		log.Printf("upnp service is not enabled: %v", upnpErr)
	}
	if wakeHost, wakeErr := enableWakeService(networkAccess); wakeErr == nil {
		handler.EnableWake(wakeHost)
		log.Print("wake service is enabled; /api/v1/wake/send will be admitted through the loopback")
	} else {
		log.Printf("wake service is not enabled: %v", wakeErr)
	}
	// beta.4: read-only DHCP lease observation backed by the
	// dnsmasq lease file. The lease path is a flag so a
	// deployment that moves the dnsmasq lease directory can
	// re-point the observation without code changes.
	leasePath := *flagDhcpLeaseFile
	if leasePath == "" {
		leasePath = "/var/lib/misc/dnsmasq.leases"
	}
	handler.EnableDHCP(agent.NewDhcpHost(agent.FileLeaseReader(leasePath), networkAccess, leasePath))
	// beta.4: read-only firewall snapshot of the owned
	// inet/duckos table so the UI can show kernel truth.
	handler.EnableFirewall(agent.NewFirewallHost(agent.LiveSnapshotProvider(), networkAccess))
	// beta.4: typed firewall rule management. The V1 surface
	// renders FORWARD rules into the exclusively-owned
	// inet duckos_fw table with atomic apply + verify +
	// rollback; see internal/agent/fw_host.go.
	if fwrHost, fwrErr := agent.NewFirewallRulesService(
		"/var/lib/duckos-agent/fw-state",
		"/var/lib/duckos-agent/fw-stage",
		"nft",
		networkAccess,
	); fwrErr == nil {
		handler.EnableFirewallRules(fwrHost)
		log.Print("firewall rule management is enabled on inet duckos_fw (forward rules only)")
	} else {
		log.Printf("firewall rule management is not enabled: %v", fwrErr)
	}
	// Backup export: signed, durable envelopes over the full
	// authoritative state inventory. The per-host signing pair is
	// integrity material, not release signing; without it exports
	// report honestly unavailable.
	if signerPair, signErr := backup.LoadOrCreateSigningKey(agent.StandardPrivateAgentDir + "/vault"); signErr == nil {
		handler.EnableBackupExport(agent.NewBackupExportHost(backup.Signer(signerPair.Signer()), buildinfo.Version, ""))
		// Envelope restore: staging + executor-driven recovery over
		// the signed archive. Keys are the operator-pinned upgrade
		// trust anchors (the same list --upgrade-keys-file loads);
		// without them imports refuse fail-closed.
		if envHost, envErr := agent.NewEnvelopeRestoreHost(backupRestoreExecutorFor(agent.StandardPrivateAgentDir), agent.StandardPrivateAgentDir+"/backup-staging", upgradeKeyList(*upgradeKeysFile)); envErr == nil {
			// CA protective review: the trusted live root is the
			// composition root's decision; requests naming another
			// root are refused.
			envHost.SetLiveRoot(*restoreLiveRoot)
			handler.EnableEnvelopeRestore(envHost)
			log.Print("envelope restore is armed; imports verify against the operator key list")
		} else {
			log.Printf("envelope restore is not armed: %v", envErr)
		}
		log.Print("backup export is enabled; envelopes are signed with the per-host integrity key")
	} else {
		log.Printf("backup export is not enabled: %v", signErr)
	}
	if frrHost, err := enableFRRService(*frrNetNS, *frrPathspace, *frrStateDir, networkAccess); err == nil {
		defer frrHost.Close()
		handler.EnableFRR(frrHost)
		log.Print("frr service is enabled; BGP apply/status will be admitted through the loopback")
	} else {
		log.Printf("frr service is not enabled: %v", err)
	}
	// Port security (P012): the desired journal lives in the agent's
	// private dir; mutations and the reconcile run through the
	// duck-link-launcher. Reconcile-on-start re-applies the journal
	// once the agent is up; failures are recorded, never fatal.
	portSecHost := agent.NewPortSecurityHost(agent.StandardPrivateAgentDir)
	// CA-008: the VXLAN dataplane surface joins the production chain —
	// the manager drives the duck-link-launcher client, the Safe Apply
	// transaction journal lives in the agent's private state dir, and
	// a failed controller open keeps the mutation surface fail-closed
	// (the host still answers honest status reads).
	vxlanManager := vxlan.NewManager(agent.StandardPrivateAgentDir, brportlaunch.NewClient())
	// CA-008 two-VM witness: the rendered input chain drops VXLAN
	// underlay packets (UDP dstport 4789) on the underlay device, so
	// the overlay never passed traffic after an agent restart. The
	// underlay firewall hook installs a dedicated chain in the owned
	// table and is re-installed by every apply/reconcile, so the
	// accepts are product state, not a lab accommodation.
	vxlanManager.UnderlayFirewall = vxlanUnderlayFirewall(vxlanManager, nftlaunch.NewClient())
	// Late-bound hook for the managed-routing adapter: the network
	// service is constructed after the vxlan manager, so the callback
	// resolves the underlay reinstall through this variable.
	vxlanUnderlayHook = func() error {
		cfg, err := vxlanManager.Desired()
		if err != nil {
			return err
		}
		return vxlanUnderlayFirewall(vxlanManager, nftlaunch.NewClient())(cfg)
	}
	vxlanHost := agent.NewVxlanHost(vxlanManager, networkAccess)
	if vxlanTx, txErr := agent.OpenVxlanTransaction(vxlanManager, agent.StandardPrivateAgentDir); txErr == nil {
		vxlanHost.SetTransaction(vxlanTx)
		log.Print("vxlan transaction controller is wired; applies require operator confirmation")
	} else {
		log.Printf("vxlan transaction controller is unavailable (%v); mutations stay fail-closed", txErr)
	}
	handler.EnableVxlan(vxlanHost)
	// Restart recovery for the VXLAN dataplane: after a reboot the
	// kernel devices are gone while the durable desired plan survives,
	// so the journaled links are re-converged here — the same boot
	// reconcile the port-security and snooping hosts run. Errors are
	// logged by the manager; the Safe Apply journal stays authoritative.
	go vxlanManager.ReconcileOnStart()
	portSecHost.Access = networkAccess
	handler.EnablePortSecurity(portSecHost)
	go portSecHost.ReconcileOnStart()
	// DHCP snooping / DAI enforcement (WS4): bindings refresh from the
	// managed dnsmasq lease file; the management anti-lockout gate
	// derives from the enrolled physical bindings.
	snoopHost := agent.NewDhcpSnoopHost(agent.StandardPrivateAgentDir, *flagDhcpLeaseFile, networkAccess, nftlaunch.NewClient())
	snoopStop := make(chan struct{})
	defer close(snoopStop)
	// IPv6 Prefix Delegation service: the RFC 8415 client runs on the
	// WAN interface; committed IA_PD leases feed the durable plan. The
	// CA-009: the downstream LAN list and the DHCPv6 uplink come from
	// the canonical network journal — never from a hardcoded name.
	// The host is registered here; the client starts after the network
	// service exists (below) and only when the journal names exactly
	// one DHCPv6-capable WAN.
	pdHost := agent.NewIpv6pdHost(agent.StandardPrivateAgentDir, *flagDhcpLeaseFile, networkAccess, nil)
	handler.EnableIpv6pd(pdHost)
	snoopHost.SetMgmtPorts(func() []string {
		if enrol, err := network.ReadEnrollment(agent.StandardPrivateAgentDir); err == nil {
			names := make([]string, 0, len(enrol.Physical))
			for _, b := range enrol.Physical {
				names = append(names, b.Name)
			}
			return names
		}
		return nil
	})
	handler.EnableDhcpSnoop(snoopHost)
	go snoopHost.ReconcileOnStart()
	go snoopHost.WatchLeaseFile(snoopStop)
	var networkServiceRef *agent.NetworkService
	if service, err := enableNetworkService(wanPPPSecretsWriter(vaultStore), routerService); err == nil {
		handler.EnableNetwork(service)
		networkServiceRef = service
		log.Print("network service is enabled; apply requests will be admitted after second-stage gate")
		// F-5: the rendered inet/duckos table dies with the kernel at
		// reboot; this goroutine restores the committed render (absent
		// table only) and never delays agent readiness.
		go firewallBootReconcile(service)
		// The DNS/DHCP readiness marker: the journaled configuration is
		// the serving truth — sync the marker SYNCHRONOUSLY: the unit
		// starts After=duck-agent.service, so a goroutine raced the
		// unit's ConditionPathExists and the start skipped (live
		// witness: enabled+inactive after reboot with the marker
		// appearing a moment too late). The sync is a journal read plus
		// one render — bounded and fast.
		syncDNSReadyMarkerOnBoot()
		go bootDNSActivation()
		// The leftover apply-guard barrier from an interrupted
		// transaction bricks every later Safe Apply's Capture — release
		// the residue at boot (drop-only barriers only).
		go releaseForwardGuardOnBoot()
	} else {
		log.Printf("network service is not enabled: %v", err)
	}

	// CA-009: bind the PD manager's downstream list to the canonical
	// network journal (late-bound — the closure re-reads the current
	// configuration on every allocation decision), render the
	// delegated RA/DHCPv6/DNS sections through the same Safe Apply
	// pipeline as every other network change, derive the uplink from
	// the journal, and connect the lease lifecycle to the durable DNS
	// transactions: a delegated plan change or withdrawal re-admits
	// the current configuration (the renderer now carries the PD
	// sections) with the standing confirmation window.
	if networkServiceRef != nil {
		pdHost.SetLANs(func() []string {
			current, _, err := networkServiceRef.CurrentCandidate()
			if err != nil {
				return nil
			}
			return agent.LANIfacesFromConfig(current)
		})
		network.IPv6PDSections = func() string {
			return ipv6pd.RenderDnsmasq(pdHost.Manager().State())
		}
		if current, _, err := networkServiceRef.CurrentCandidate(); err != nil {
			log.Printf("ipv6pd: current network configuration unavailable: %v", err)
		} else if wan := agent.WANIfaceFromConfig(current); wan == "" {
			log.Print("ipv6pd: the journaled configuration names no unambiguous DHCPv6 WAN; prefix delegation stays off")
		} else {
			wanService := agent.NewIpv6pdService(wan, pdHost.Manager(), 64)
			wanService.OnPlanChange = func(st ipv6pd.State) {
				cur, id, err := networkServiceRef.CurrentCandidate()
				if err != nil {
					log.Printf("ipv6pd: plan change %s cannot read the current configuration: %v", st.Phase, err)
					return
				}
				if _, err := networkServiceRef.SubmitCandidate(id, "", cur, "ipv6pd", "IPv6 prefix delegation "+st.Phase, 300*time.Second); err != nil {
					log.Printf("ipv6pd: plan change %s could not re-admit the configuration: %v", st.Phase, err)
				}
			}
			if err := wanService.Start(); err == nil {
				defer wanService.Stop()
				log.Printf("ipv6pd: WAN DHCPv6 client is running on %s (WantPD)", wan)
			} else {
				log.Printf("ipv6pd: WAN client not started on %s: %v", wan, err)
			}
		}
	}

	// beta.4: WAN provider staging + kernel observation, wired
	// to the journal-first network service so apply composes a
	// network.Config candidate (apply rolls back automatically
	// unless confirmed).
	if wanHost, wanErr := agent.NewWanHost(
		agent.NewWanStore("/var/lib/duckos-agent/wan-providers.json"),
		networkAccess,
		networkServiceRef,
		vaultStore,
	); wanErr == nil {
		handler.EnableWAN(wanHost)
		log.Print("wan management is enabled (staging + observation + journal-first apply)")
	} else {
		log.Printf("wan management is not enabled: %v", wanErr)
	}
	qosHost, qosErr := enableQoSService(*qosStateDir)
	if qosErr == nil {
		defer qosHost.Close()
	}
	// F3 wiring helper: EnableNetworkAccess is unconditional; the QoS
	// branch only adds the QoS surface.
	wireAgentAccess(handler, networkAccess, qosHost, qosErr == nil)
	if qosErr == nil {
		log.Print("qos service is enabled; apply/rollback requests are re-authorized against the forwarded operator identity")
	} else {
		log.Printf("qos service is not enabled: %v", qosErr)
	}
	if upsHost, err := enableUPSService(); err == nil {
		handler.EnableUPS(upsHost)
		log.Print("ups service is enabled; probe requests will be admitted through the loopback")
	} else {
		log.Printf("ups service is not enabled: %v", err)
	}
	handler.EnableMigrate(agent.NewMigrateHost())
	handler.EnableSites(agent.NewSitesHost())
	enableWifiControlService(handler, networkAccess, vaultStore, vaultErr, networkServiceRef)
	handler.EnableCapability(&agent.CapabilityProber{WifiProber: agent.WifiProber{}})
	var multiwanHost *agent.MultiWANHost
	if h := enableMultiWANService(networkAccess); h != nil {
		multiwanHost = h
		handler.EnableMultiWAN(multiwanHost)
		log.Print("multiwan service is enabled; topology mutations are admitted through the loopback")
	} else {
		log.Print("multiwan service is not enabled")
	}
	// SD-WAN path quality scores the REAL recorded multiwan probes —
	// no synthetic evidence, and the authoritative selection stays in
	// the multiwan host and the route launcher.
	healthSource := func() agent.HealthSource {
		if multiwanHost == nil {
			return nil
		}
		return multiwanHealthSource{multiwanHost}
	}
	sdwanHost := agent.NewSDWANHost(sdwanQualitySource{multiwanHost}, healthSource())
	handler.EnableSDWAN(sdwanHost)
	// DDNS: persisted records, vault-resolved credentials, real
	// provider contracts. Without a vault the surface is honestly
	// read-only.
	ddnsHost := agent.NewDDNSHost(agent.StandardPrivateAgentDir+"/ddns", ddnsSecrets{vaultStore}, agent.InterfaceAddressSource{
		IfaceForWAN: func(wanID string) (string, bool) { return wanID, true },
	})
	if vaultErr == nil {
		ddnsHost.Access = networkAccess
	}
	handler.EnableDDNS(ddnsHost)
	// Explain-why: the full path-chain engine over the REAL runtime
	// sources — kernel link facts, the nftables ruleset through the
	// privileged launcher, the main routing table, dnsmasq records,
	// and multiwan health.
	explainHost := agent.NewExplainHost(
		func() agent.LinkFactsSnapshot { return agent.ReadLinkFacts("/sys/class/net") },
		func(ctx context.Context) ([]byte, error) { return agent.NftRulesetJSON(ctx) },
		func(ctx context.Context) ([]byte, error) { return agent.MainRouteTable(ctx) },
		agent.NewProductionLinuxObjectsHostWithPathspace(*frrPathspace),
		func() map[string]string {
			if multiwanHost == nil {
				return nil
			}
			return multiwanHost.MemberHealth()
		},
	)
	handler.EnableExplain(explainHost)
	handler.EnableTime(agent.NewTimeHost())
	enableHistoryService(handler, collector, multiwanHost)
	if portalHost, perr := agent.OpenPortalHost("/var/lib/duckos-agent/portal", agent.ProductionPortalNFT(), networkAccess); perr != nil {
		log.Printf("portal service is not enabled: %v", perr)
	} else {
		portalHost.RequireSafeApplyConfiguration()
		portalHost.NetworkGuard = agent.GuestNetworkGuard(networkServiceRef)
		// Journal-first portal configuration: the only production
		// path past the RequireSafeApplyConfiguration gate. Hotel
		// check-in flows through the same transaction service.
		if portalApply, perr := agent.NewPortalApplyService(agent.StandardPrivateAgentDir+"/portal-state", portalHost, networkAccess); perr == nil {
			handler.EnablePortalApply(portalApply)
			defer portalApply.Close()
			log.Print("portal journal-first safe apply is armed; configuration changes require operator confirmation")
		} else {
			log.Printf("portal journal-first apply is not armed: %v", perr)
		}
		// Reconcile the owned guest table before exposing authorization.
		portalCtx, portalCancel := context.WithCancel(context.Background())
		defer portalCancel()
		defer portalHost.Close()
		if err := portalHost.Reconcile(portalCtx); err != nil {
			log.Printf("portal startup reconciliation unavailable: %v", err)
		}
		go portalHost.Run(portalCtx)
		handler.EnablePortal(portalHost)
		log.Print("portal observation/session service is enabled; configuration requires canonical Safe Apply")
		if hotelHost, herr := agent.OpenHotelHost("/var/lib/duckos-agent/hotel", portalHost, networkAccess); herr != nil {
			log.Printf("hotel service is not enabled: %v", herr)
		} else {
			handler.EnableHotel(hotelHost)
			log.Print("hotel preset inventory is enabled; unsupported access-code/QoS enforcement is refused")
		}
	}
	modemControl := agent.NewModemControl(agent.StandardPrivateAgentDir, agent.MMcliRunner())
	modemControl.RequireSafeApply = true
	// Secret flows (SIM PIN/PUK unlock, PAP/CHAP credentials) ride the
	// ModemManager D-Bus transport; credentials resolve from the vault
	// and never reach argv, logs, or diagnostics. When the vault is
	// unavailable the pap/chap flows stay honestly unsupported.
	modemControl.DBus = agent.MMDbus{}
	if vaultErr == nil {
		modemControl.Secrets = vaultStore.Resolver()
	}
	handler.EnableModems(modemControl.Runner)
	handler.EnableModemControl(modemControl, networkAccess)
	handler.EnableDiagJobRunner(agent.NewDiagJobRunnerHost(diagHost, networkAccess))
	handler.EnableWebhooks(agent.NewWebhookHost(agent.StandardPrivateAgentDir))
	handler.EnableRadius(agent.NewRadiusHost(agent.StandardPrivateAgentDir))
	handler.EnableIntCA(agent.NewIntCAHost(agent.StandardPrivateAgentDir))
	acmeHost := agent.NewAcmeHost(agent.StandardPrivateAgentDir, networkAccess)
	handler.EnableAcme(acmeHost)
	acmeHost.StartRenewalScheduler()
	if *acmeDeployRoot != "" {
		if err := acmeHost.SetDeployRoot(*acmeDeployRoot); err != nil {
			log.Printf("acme deploy root refused: %v", err)
		}
	}
	// TLS-ALPN-01: serve the responder on a pre-bound listener
	// (systemd socket activation). The agent never binds :443 itself —
	// it holds no CAP_NET_BIND_SERVICE by design.
	if activated := socketActivatedListeners(); len(activated) > 0 {
		acmeHost.ALPNListener(activated[0])
		log.Print("acme TLS-ALPN-01 responder attached to the socket-activated listener")
	}
	handler.EnableExternalTunnels(agent.NewExternalTunnelsHost())
	netToolsStore := diagjob.NewStore()
	handler.EnableNetTools(agent.NewNetToolsHost(netToolsStore))
	// The journal-first intent service owns production connect and
	// disconnect: every bearer change is a confirmed transaction and
	// the committed intent governs the reconciler. The legacy inline
	// gate stays armed for hosts without the journal service.
	if cellularApply, cerr := agent.NewCellularApplyService(agent.StandardPrivateAgentDir+"/cellular-state", modemControl, networkAccess); cerr == nil {
		handler.EnableCellularApply(cellularApply)
		defer cellularApply.Close()
		modemControl.RequireSafeApply = true
		go cellularIntentReconciler(modemControl, cellularApply)
		log.Print("cellular journal-first safe apply is armed; bearer changes require operator confirmation")
	} else {
		log.Printf("cellular journal-first apply is not armed: %v", cerr)
	}
	enableWatchdogService(handler, networkAccess)
	if err := lifecycle.Serve(listener, handler); err != nil {
		log.Fatal(err)
	}
}

// bootstrapFreshNetworkJournal honours the installer-prepared sentinel. On a
// supported first install the installer creates /var/lib/duckos-agent/network
// as a private directory and places the strictly-owned `.installer-prepared`
// marker. The Agent owns its own durable journal (state.OpenExisting refuses
// to fabricate it) so the Agent — not the installer — is the legitimate
// authority to perform the initial persistence. When the sentinel is present
// and `state.json` is missing, this function initialises the journal through
// state.Open with the minimal valid network configuration (one management LAN
// declared from the root-enrolled physical bindings so the verifier can
// admit; addresses intentionally empty until the first apply), removes the
// sentinel, and lets the engine's bootstrap goroutine reconcile Current with
// the live kernel on the next startup. A sentinel without a missing journal
// is treated as a stale flag and removed without touching existing durable
// state.
func bootstrapFreshNetworkJournal() error {
	storeDir := agent.ResolveNetworkStateDir()
	sentinel := filepath.Join(storeDir, ".installer-prepared")
	stateFile := filepath.Join(storeDir, "state.json")
	sentinelInfo, sentinelErr := os.Lstat(sentinel)
	if sentinelErr != nil {
		if errors.Is(sentinelErr, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("inspect installer-prepared sentinel: %w", sentinelErr)
	}
	if sentinelInfo.Mode()&0077 != 0 || !sentinelInfo.Mode().IsRegular() {
		return fmt.Errorf("installer-prepared sentinel has unsafe mode/type")
	}
	if _, err := os.Lstat(stateFile); err == nil {
		// An installer-prepared sentinel next to an existing journal is
		// stale; clear the marker so subsequent boots do not retry.
		if err := os.Remove(sentinel); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("clear stale installer-prepared sentinel: %w", err)
		}
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("inspect network state file: %w", err)
	}
	enrollment, err := network.ReadEnrollment(agent.StandardPrivateAgentDir)
	if err != nil {
		return fmt.Errorf("read root enrollment for first-boot baseline: %w", err)
	}
	if err := enrollment.Validate(); err != nil {
		return fmt.Errorf("validate root enrollment for first-boot baseline: %w", err)
	}
	initial, err := buildFirstBootBaselineConfig(enrollment)
	if err != nil {
		return fmt.Errorf("build first-boot baseline config: %w", err)
	}
	validate := func(raw json.RawMessage) error {
		_, err := network.Decode(raw)
		return err
	}
	store, err := state.Open(storeDir, initial, validate)
	if err != nil {
		return fmt.Errorf("initialize network journal from installer-prepared sentinel: %w", err)
	}
	if closeErr := store.Close(); closeErr != nil {
		log.Printf("first-boot network journal close reported %v", closeErr)
	}
	// Render the seeded baseline and persist the networkd artifacts so the
	// managed-routing adapter's "before"-state drift check finds the
	// artifacts it expects on the very first apply. The journal alone is
	// not enough: the adapter compares the rendered plan against the live
	// /etc/systemd/network directory, and a missing artifact there causes
	// every later apply to be refused with "managed artifact drift;
	// explicit reconciliation required". Rendering here keeps the durable
	// intent and the artifact directory coherent without forcing the
	// operator to issue a no-op UI apply before any real change can land.
	if err := persistBaselineArtifacts(initial); err != nil {
		log.Printf("first-boot baseline networkd artifact render reported %v", err)
	}
	if err := os.Remove(sentinel); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("clear installer-prepared sentinel: %w", err)
	}
	return nil
}

// persistBaselineArtifacts writes the rendered networkd unit files from the
// supplied baseline configuration into the canonical
// /etc/systemd/network directory. The function is only used by the first-boot
// baseline path so a freshly installed host reaches a coherent
// journal+artifact state without a manual reconcile round-trip. All writes
// are bounded by the standard 0700/0600 root ownership contract of the
// artifact directory.
func persistBaselineArtifacts(raw json.RawMessage) error {
	if runtime.GOOS != "linux" || os.Geteuid() != 0 {
		return nil
	}
	cfg, err := network.Decode(raw)
	if err != nil {
		return fmt.Errorf("decode baseline for artifact render: %w", err)
	}
	plan, err := network.Render(cfg)
	if err != nil {
		return fmt.Errorf("render baseline plan: %w", err)
	}
	// The externally-managed first-boot baseline has no owned profiles.
	// It must not trigger a manager-wide reload of unrelated host state.
	if len(plan.Networkd) == 0 {
		return nil
	}
	dir, err := os.OpenRoot("/etc/systemd/network")
	if err != nil {
		return fmt.Errorf("open /etc/systemd/network: %w", err)
	}
	defer dir.Close()
	written := 0
	for name, body := range plan.Networkd {
		f, err := dir.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0644)
		if err != nil {
			return fmt.Errorf("write %s: %w", name, err)
		}
		if _, err := f.WriteString(body); err != nil {
			f.Close()
			return fmt.Errorf("write %s: %w", name, err)
		}
		if err := f.Close(); err != nil {
			return fmt.Errorf("close %s: %w", name, err)
		}
		written++
	}
	if err := exec.Command("networkctl", "reload").Run(); err != nil {
		log.Printf("first-boot baseline networkd reload reported %v", err)
	}
	log.Printf("first-boot baseline wrote %d networkd artifacts", written)
	return nil
}

// buildFirstBootBaselineConfig seeds the durable network journal with an
// empty Config. The pre-scope-isolation version declared every physical
// binding as a manage-by-default LAN with the kernel's live IPv4
// addresses folded in. That worked when the only root-enrolled binding
// was the management NIC owned by dhcpcd and the durable intent could
// describe it without claiming it. Once an enrollment can flag any
// binding as externally managed (the management NIC is the canonical
// case) the same baseline would either describe a foreign manager's
// interface (re-introducing the exact eth0.network defect the scope
// isolation work was meant to eliminate) or describe bare lab NICs that
// fail the strict Config validation chain ("at least one static
// management LAN is required", "managed LAN cannot accept upstream
// DHCP or RA", "management interface requires an address acquisition
// method"). The Render layer treats an empty Interfaces slice as a
// documented coherent state that simply destroys the duckos nftables
// table and emits no networkd profiles, so the journal opens, the
// network service is admitted, and the operator populates the durable
// intent via Safe Apply.
func buildFirstBootBaselineConfig(e network.Enrollment) (json.RawMessage, error) {
	if len(e.Physical) == 0 {
		return nil, errors.New("enrollment has no physical bindings")
	}
	_ = e
	cfg := struct {
		Version    int   `json:"version"`
		Interfaces []any `json:"interfaces"`
		Routes     []any `json:"routes"`
		Firewall   any   `json:"firewall"`
		DNS        any   `json:"dns"`
	}{
		Version: 1,
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		return nil, err
	}
	return raw, nil
}

// liveAddressesForEnrollment queries the live kernel for the addresses
// currently assigned to each physical binding, returning a per-interface
// list of canonical CIDR strings. The query is intentionally bounded — a
// first-boot helper, not a steady-state reconnaissance.
func liveAddressesForEnrollment(bindings []network.PhysicalBinding) map[string][]string {
	out := map[string][]string{}
	if runtime.GOOS != "linux" || os.Geteuid() != 0 {
		return out
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	raw, err := ipRawExec(ctx, "-j", "-d", "address", "show")
	if err != nil {
		log.Printf("first-boot live address probe exec failed: %v", err)
		return out
	}
	log.Printf("first-boot live address probe raw bytes=%d", len(raw))
	var records []ipLinkAddressRaw
	if jerr := json.Unmarshal(raw, &records); jerr != nil {
		log.Printf("first-boot live address probe json: %v", jerr)
		return out
	}
	log.Printf("first-boot live address probe records=%d", len(records))
	want := map[string]bool{}
	for _, b := range bindings {
		want[b.Name] = true
	}
	log.Printf("first-boot live address probe want=%v", want)
	for _, r := range records {
		log.Printf("first-boot live address probe record link=%q addrs=%d", r.Link, len(r.AddrInfo))
		if !want[r.Link] {
			continue
		}
		for _, info := range r.AddrInfo {
			if info.Local == "" || info.PrefixLen <= 0 {
				continue
			}
			// Skip IPv6 link-local and IPv6 unique-local addresses so the
			// kernel-assigned link-local on every interface does not
			// collide with the validator's overlap detection (all
			// interfaces share fe80::/10).
			if info.Family == "inet6" {
				continue
			}
			cidr := fmt.Sprintf("%s/%d", info.Local, info.PrefixLen)
			if _, err := netip.ParsePrefix(cidr); err == nil {
				out[r.Link] = append(out[r.Link], cidr)
			}
		}
	}
	log.Printf("first-boot live address probe -> %d interfaces", len(out))
	return out
}

type ipLinkAddressRaw struct {
	Link     string             `json:"ifname"`
	AddrInfo []ipAddrInfoFields `json:"addr_info"`
}

type ipAddrInfoFields struct {
	Family    string `json:"family"`
	Local     string `json:"local"`
	PrefixLen int    `json:"prefixlen"`
}

// enableNetworkService constructs the network service if an enrollment and a
// network state directory exist on the host. It performs the second-stage
// cold-boot gate so the service never reports "ready" without a real kernel
// capture/compare against the journaled intent. A missing enrollment, journal
// or unsafe state leaves the service disabled; the Agent still serves its
// observation endpoints. The full managed routing adapter wiring is part of
// R1.4; this entry point is intentionally small so R1.2 only depends on the
// second-stage gate.
// wanPPPSecretsWriter binds the vault-backed pppd secret-file writer
// when the vault is open; nil keeps the dialer channel fail-closed.
func wanPPPSecretsWriter(vault *agent.VaultLifecycle) network.PPPSecretsWriter {
	if vault == nil {
		return nil
	}
	return &agent.PPPSecretFileWriter{Secrets: vault}
}

func enableNetworkService(pppSecrets network.PPPSecretsWriter, router ...network.RouterServiceControl) (*agent.NetworkService, error) {
	if err := bootstrapFreshNetworkJournal(); err != nil {
		return nil, err
	}
	enrollment, err := network.ReadEnrollment(agent.StandardPrivateAgentDir)
	if err != nil {
		return nil, err
	}
	kernel, err := newBootKernel(enrollment)
	if err != nil {
		return nil, err
	}
	collector := network.ManagementEvidenceCollector{
		Netlink:    linuxNetlink{},
		ProcNet:    linuxProcNet{},
		LLDPProbe:  linuxLLDPProbe{},
		OwnerAllow: linkOwnerAllow(enrollment),
	}
	deps := agent.ManagedRoutingDeps{
		Enrollment:       enrollment,
		BootKernel:       kernel,
		Evidence:         collector,
		BootGuard:        network.VerifyRoutingBootGuard,
		PrivateAgentDir:  agent.StandardPrivateAgentDir,
		NetworkStoreDir:  agent.ResolveNetworkStateDir(),
		PPPSecretsWriter: pppSecrets,
		RouteLauncher:    routelaunch.NewClient(),
		PostFirewallApply: func() {
			if vxlanUnderlayHook == nil {
				return
			}
			if err := vxlanUnderlayHook(); err != nil {
				log.Printf("vxlan: post-apply underlay reinstall failed: %v", err)
			} else {
				log.Print("vxlan: post-apply underlay rules re-installed")
			}
		},
	}
	if len(router) > 0 {
		deps.RouterService = router[0]
	}
	// DNS service channel: wire it whenever the packaged artifact
	// directory exists. The convergence half requires the privileged
	// Linux Agent; an unusable half refuses the whole channel instead
	// of letting a Safe Apply swap the configuration silently.
	if info, err := os.Lstat(agent.StandardDNSArtifactsDir); err == nil && info.IsDir() {
		host, err := network.NewDNSServiceHost()
		if err != nil {
			return nil, fmt.Errorf("DNS service channel: %w", err)
		}
		deps.DNSArtifactsDir = agent.StandardDNSArtifactsDir
		deps.DNSService = network.NewDNSServiceConverger(host)
	}
	return agent.NewManagedRoutingService(deps)
}

// enableWifiHost probes the host's real wireless capability at
// startup. Without radios the capability is honestly unsupported and
// the UI surfaces the reason; a detection failure never blocks the
// unrelated Agent surfaces.
// enableWifiControlService wires the production Wi-Fi control plane:
// the durable plan in the agent state directory, the vault resolver,
// the privileged hostapd boundary, the iw station observer, the LAN
// bridge seam from the network journal and the journal-first safe
// apply service, then reconciles the runtime to the journaled plan
// once at startup. The reconciliation is best-effort and never blocks
// boot: failures land in the status surface and the operator sees the
// honest reason.
func enableWifiControlService(handler *agent.Handler, networkAccess identityAccess, vaultLifecycle *agent.VaultLifecycle, vaultErr error, networkServiceRef *agent.NetworkService) {
	var secrets agent.WifiSecretResolver
	if vaultErr != nil || vaultLifecycle == nil {
		log.Print("wifi passphrases are unavailable: vault is disabled; AP plans with personal security will report unsupported")
	} else {
		secrets = vaultLifecycle.Resolver()
	}
	service, serviceErr := hostapd.NewServiceHost()
	if serviceErr != nil {
		log.Printf("wifi runtime boundary is unavailable on this host: %v", serviceErr)
	}
	var boundary agent.WifiServiceBoundary
	if serviceErr == nil {
		boundary = service
	}
	host := agent.NewWifiControlHost(
		agent.StandardPrivateAgentDir,
		secrets,
		boundary,
		agent.WifiProber{},
		agent.IwStations{},
	)
	host.Access = networkAccess
	// LAN attachment is validated against the journaled network
	// configuration: an AP never activates detached from the LAN by
	// accident.
	host.Bridges = func() []string {
		if networkServiceRef == nil {
			return nil
		}
		current, _, err := networkServiceRef.CurrentCandidate()
		if err != nil {
			return nil
		}
		cfg, err := network.Decode(current)
		if err != nil {
			return nil
		}
		var bridges []string
		for _, iface := range cfg.Interfaces {
			if iface.Kind == "bridge" {
				bridges = append(bridges, iface.Name)
			}
		}
		return bridges
	}
	host.RequireSafeApply = true
	handler.EnableWifi(host)
	if applySvc, applyErr := agent.NewWifiApplyService(agent.StandardPrivateAgentDir+"/wifi-state", host, networkAccess); applyErr == nil {
		handler.EnableWifiApply(applySvc)
		defer applySvc.Close()
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), agent.WifiApplyTimeout)
			defer cancel()
			if err := applySvc.StartupReconcile(ctx); err != nil {
				log.Printf("wifi startup reconciliation: %v", err)
				return
			}
			log.Print("wifi runtime is reconciled to the journaled plan")
		}()
	} else {
		log.Printf("wifi journal-first apply is not armed: %v", applyErr)
	}
}

// enableMultiWANService loads the persisted topology, wires durable
// persistence and the mutation surface, and starts the production
// health monitor with route-table ownership when the topology
// declares groups. A load failure disables the service honestly
// instead of starting from partial state.
func enableMultiWANService(networkAccess identityAccess) *agent.MultiWANHost {
	store := agent.NewMultiWANStore("/var/lib/duckos-agent/multiwan-topology.json")
	topology, err := store.Load()
	if err != nil {
		log.Printf("multiwan service is not enabled: load topology: %v", err)
		return nil
	}
	if topology.SchemaVersion == "" {
		topology.SchemaVersion = multiwan.SchemaVersion
	}
	host, err := agent.NewMultiWANHost(topology)
	if err != nil {
		log.Printf("multiwan service is not enabled: %v", err)
		return nil
	}
	host.Access = networkAccess
	if err := host.AttachStore(store); err != nil {
		log.Printf("multiwan service is not enabled: %v", err)
		return nil
	}
	// Production mutation boundary: the scoped duck-route-launcher
	// (CAP_NET_ADMIN, closed allowlist over private tables
	// 10000-10999 and rule band 20000-21998). When the launcher is
	// reachable the applier is attached, read-only mode is lifted and
	// the first monitor round reconciles the persisted selections at
	// boot (startup recovery). Without the launcher the service stays
	// honestly read-only.
	launcher := routelaunch.NewClient()
	if launcher.Available() {
		applier := agent.MultiWANRouteApplier{Launcher: launcher}
		if err := host.AttachApplier(applier); err != nil {
			log.Printf("multiwan route applier is not attached: %v", err)
			host.SetReadOnlyReason("multiwan_route_launcher_and_safe_apply_required")
		} else {
			host.SetReadOnlyReason("")
			log.Print("multiwan scoped route launcher is attached; topology changes are live")
		}
	} else {
		host.SetReadOnlyReason("multiwan_route_launcher_and_safe_apply_required")
		log.Print("multiwan scoped route launcher is unreachable; topology stays read-only")
	}
	if err := host.StartMonitoring(context.Background(), multiwan.PingRunner{}); err != nil {
		log.Printf("multiwan monitor is not started: %v", err)
	} else {
		log.Printf("multiwan monitor started with %d group(s)", len(topology.Groups))
	}
	return host
}

// enableHistoryService wires the bounded metrics history: a real
// sampler over the overview collector plus kernel counters, with the
// multi-WAN round trips when a monitor is running. Sampling cadence
// is bounded by the host.
func enableHistoryService(handler *agent.Handler, collector *observe.Collector, multiwanHost *agent.MultiWANHost) {
	var rtt func() map[string]int64
	if multiwanHost != nil {
		rtt = multiwanHost.LastProbeRTT
	}
	history := observe.NewHistory(observe.HistoryDefaultSamples)
	host, err := agent.NewHistoryHost(history, linuxHistorySampler(collector, rtt))
	if err != nil {
		log.Printf("history service is not enabled: %v", err)
		return
	}
	host.StartSampling(context.Background(), 30*time.Second)
	handler.EnableHistory(host)
	log.Print("history service is enabled; bounded samples are admitted through the loopback")
}

// enableWatchdogService wires the production watchdog: observe-only
// targets (launcher reachability, state disk, DHCP lease evidence)
// plus the owned dnsmasq restart path with bounded budget and Safe
// Mode. It never reboots and never touches security policies.
func enableWatchdogService(handler *agent.Handler, networkAccess identityAccess) {
	wd := agent.DefaultWatchdog(func() bool { return nftlaunch.NewClient().Available() }, agent.StandardPrivateAgentDir, "/var/lib/duckos-dnsmasq/leases", nil)
	host := agent.NewWatchdogHost(wd, networkAccess)
	handler.EnableWatchdog(host)
	go wd.Run(context.Background())
	log.Print("watchdog service is enabled; bounded restarts with safe-mode latch are active")
}

// cellularReconciler keeps the active cellular profile connected with
// the bounded backoff policy owned by the control host. The loop never
// reboots the host and never mutates anything beyond the ModemManager
// bearer lifecycle; every state lands in the status surface.
func cellularReconciler(host *agent.ModemControl) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for range ticker.C {
		ctx, cancel := context.WithTimeout(context.Background(), agent.CellularConnectTimeout+agent.CellularStatusTimeout)
		_, _ = host.Reconcile(ctx)
		cancel()
	}
}

// cellularIntentReconciler converges the modem to the durably
// committed intent: a committed connected intent keeps the profile up
// with bounded backoff, a committed disconnected intent keeps the
// bearer down across restarts. Without a committed intent the loop
// never activates anything on its own.
func cellularIntentReconciler(host *agent.ModemControl, apply *agent.CellularApplyService) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for range ticker.C {
		intent, err := apply.DesiredIntent()
		if err != nil {
			continue
		}
		if intent.Desired != cellular.IntentConnected && intent.Desired != cellular.IntentDisconnected {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), agent.CellularConnectTimeout+agent.CellularStatusTimeout)
		_, _ = host.ReconcileIntent(ctx, &intent)
		cancel()
	}
}

// linkOwnerAllow returns the bounded set of links the root enrollment
// declares as Agent-owned. The verifier consults it when collecting
// evidence on real hosts; tests can replace it through the deps surface.
func linkOwnerAllow(e network.Enrollment) map[string]bool {
	out := make(map[string]bool, len(e.Physical))
	for _, b := range e.Physical {
		out[b.Name] = true
	}
	return out
}

func recoverNetworkArtifacts() error {
	// On a fresh install this oneshot precedes the normal Agent. Only the
	// installer sentinel authorizes creating the empty first-boot journal.
	if err := bootstrapFreshNetworkJournal(); err != nil {
		return err
	}
	e, err := network.ReadEnrollment("/var/lib/duckos-agent")
	if err != nil {
		return err
	}
	s, err := state.OpenExisting("/var/lib/duckos-agent/network", func(raw json.RawMessage) error { _, err := network.Decode(raw); return err })
	if err != nil {
		return err
	}
	defer s.Close()
	d, err := network.OpenArtifactDirectory("/etc/systemd/network")
	if err != nil {
		return err
	}
	defer d.Close()
	kernel, err := newBootKernel(e)
	if err != nil {
		return err
	}
	return network.RecoverRoutingArtifacts(context.Background(), s, d, e, kernel)
}

// newBootKernel constructs the root-enrolled kernel used to validate the live
// state of private route tables and policy rules before networkd is allowed
// to start. It refuses anything that is not already proven eligible to drive
// a kernel mutation.
func newBootKernel(e network.Enrollment) (network.BootKernel, error) {
	if err := e.Validate(); err != nil {
		return nil, err
	}
	if !e.NetworkdReload || !e.PolicyRouting {
		return nil, errors.New("boot routing recovery authority is absent")
	}
	rk, err := network.NewRoutedKernel(e)
	if err != nil {
		return nil, err
	}
	return network.RoutedBootKernel{Kernel: rk}, nil
}

// enableQoSService constructs the production QoS host.
// The host is wired only on Linux; non-Linux builds
// leave the host nil and the Agent reports
// qos_unavailable through the loopback API. The
// factory is the single point that resolves the
// LinuxRunner; tests inject a different factory.
//
// DV03 (L-tier): the guarded durable coordinator is
// integrated via qos.LinuxRunner + qos.NewController +
// agent.NewQoSHost. The factory is invoked once at
// host construction; if the production runner reports
// an error (e.g. missing tc(8) or iproute2) the Agent
// still serves the IPC but reports qos_unavailable on
// /agent/v1/qos/apply, never fake ready.
func enableQoSService(stateDir string) (*agent.QoSHost, error) {
	return agent.NewQoSHost(func() (*qos.Controller, error) { return defaultQoSControllerFactory(stateDir) })
}

// defaultQoSControllerFactory returns the production
// factory. The factory is split from enableQoSService
// so tests and cross-builds can substitute their own
// runner without touching the main wiring.
func defaultQoSControllerFactory(stateDir string) (*qos.Controller, error) {
	var executor qos.TCObserver
	if tclaunch.NewClient().Available() {
		// The agent runs with an empty capability bounding set; the
		// scoped tc launcher owns the CAP_NET_ADMIN boundary.
		executor = qos.NewLauncherExecutor(tclaunch.NewClient())
		log.Print("qos mutations travel through the scoped tc launcher")
	}
	runner, err := qos.OpenOwnedRunner(stateDir, executor)
	if err != nil {
		return nil, err
	}
	c, err := qos.NewController(runner)
	if err != nil {
		return nil, err
	}
	return c, nil
}

// enableUPSService constructs the UPS host. The
// host is wired only on Linux; non-Linux builds
// leave the host nil and the Agent reports
// ups_unavailable through the loopback API. The
// factory is the single point that resolves the
// production Runner.
func enableUPSService() (*agent.UPSHost, error) {
	return agent.NewUPSHost(defaultUPSProberFactory)
}

// defaultUPSProberFactory returns the production
// factory. The factory is split from
// enableUPSService so tests and cross-builds can
// substitute their own runner without touching
// the main wiring.
func defaultUPSProberFactory() *ups.Runner {
	return ups.NewRunner(nil)
}

// enableUpgradeService wires the real upgrade
// orchestrator. The orchestrator owns the durable
// ReleaseStore-backed state (Active / Previous /
// Candidate / History) and is the canonical source of
// truth for /agent/v1/upgrade.
//
// DV07 production-path (critical fix): the previous
// wiring passed nil ReleaseStorage + nil keys, which
// produced a disconnected orchestrator that accepted
// any signature and persisted state to nowhere. The
// production wiring now:
//
//   - opens the durable ReleaseStore at --upgrade-store-dir
//     (an owned 0700 directory). An empty dir disables
//     the service (the IPC route returns 503 upgrade_unavailable).
//   - loads ed25519 public keys from --upgrade-keys-file
//     (one or more hex strings, one per line). An empty
//     file disables signature verification (the IPC
//     route refuses every Stage until at least one key
//     is registered).
//
// Both the dir and the keys file are validated before
// the orchestrator is constructed; a misconfiguration
// is logged once and the IPC layer surfaces the failure.
func enableUpgradeService(storeDir, keysFile string) *upgrade.Orchestrator {
	if storeDir == "" {
		log.Print("upgrade service disabled: --upgrade-store-dir is empty; IPC route will report upgrade_unavailable")
		return nil
	}
	store, err := upgrade.NewReleaseStore(storeDir, 0)
	if err != nil {
		log.Printf("upgrade service disabled: release store at %q: %v", storeDir, err)
		return nil
	}
	var keys []ed25519.PublicKey
	if keysFile != "" {
		loaded, err := loadUpgradeKeys(keysFile)
		if err != nil {
			log.Printf("upgrade service disabled: keys file %q: %v", keysFile, err)
			return nil
		}
		keys = loaded
	}
	if len(keys) == 0 {
		log.Print("upgrade service disabled: --upgrade-keys-file is empty or had no valid keys; Stage will refuse every package")
		return nil
	}
	orch, err := upgrade.OpenDurableOrchestrator(store, keys, runtime.GOARCH)
	if err != nil {
		log.Printf("upgrade service disabled: durable recovery failed: %v", err)
		return nil
	}
	return orch
}

func loadPrivateText(path string) (string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return "", fmt.Errorf("private file cannot be read: %w", err)
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0037 != 0 || info.Size() > 256 {
		return "", errors.New("private file must be regular, bounded, and mode 0600 or 0640")
	}
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("private file cannot be opened: %w", err)
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return "", errors.New("private file changed while opening")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("private file cannot be read: %w", err)
	}
	value := strings.TrimSpace(string(data))
	if len(value) < 32 || len(value) > 128 {
		return "", errors.New("private file value has invalid length")
	}
	return value, nil
}

// loadUpgradeKeys reads a newline-delimited file of
// hex-encoded ed25519 public keys (32 bytes each, hex =
// 64 chars).
func loadUpgradeKeys(path string) ([]ed25519.PublicKey, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read keys file: %w", err)
	}
	var out []ed25519.PublicKey
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		raw, err := hex.DecodeString(line)
		if err != nil {
			return nil, fmt.Errorf("decode key %q: %w", line, err)
		}
		if len(raw) != ed25519.PublicKeySize {
			return nil, fmt.Errorf("key %q: bad length %d (want %d)", line, len(raw), ed25519.PublicKeySize)
		}
		out = append(out, ed25519.PublicKey(raw))
	}
	return out, nil
}

// enableZTPService wires the durable ZTP redemption
// manager. The Manager is rooted at the production key
// file (0600 mode, owner=root) and a durable journal
// directory; the key bytes never appear in argv, logs,
// audit or non-secret DTO. A short / missing / wrong-mode
// key surfaces an explicit error so the Agent refuses to
// mint or redeem bootstrap tokens — the IPC layer then
// reports ztp_unavailable (no fake readiness).
//
// C-blocker #10: this is the production boundary the
// audit requires. Unit-level wiring of NewManager
// without a key loader does NOT satisfy DV10.
func enableZTPService(keyFile, journalDir string) (*agent.ZTPHost, error) {
	if keyFile == "" {
		return nil, errors.New("ztp: production key file is required")
	}
	if journalDir == "" {
		return nil, errors.New("ztp: durable journal directory is required")
	}
	info, err := os.Stat(keyFile)
	if err != nil {
		return nil, fmt.Errorf("ztp: key file: %w", err)
	}
	mode := info.Mode()
	if mode&0o077 != 0 {
		return nil, fmt.Errorf("ztp: key file mode %v is too permissive (must be 0600)", mode)
	}
	raw, err := os.ReadFile(keyFile)
	if err != nil {
		return nil, fmt.Errorf("ztp: key file read: %w", err)
	}
	// The audit requires minimum entropy/length. A short
	// key is the easiest way to fake the production path
	// in tests; reject anything below 32 bytes so a
	// stub key file is never silently accepted.
	if len(raw) < 32 {
		return nil, fmt.Errorf("ztp: key file too short (need >=32 bytes, got %d)", len(raw))
	}
	mgr, err := ztp.OpenManager(journalDir, raw)
	if err != nil {
		return nil, fmt.Errorf("ztp: open manager: %w", err)
	}
	return agent.NewZTPHost(mgr), nil
}

// enableWireguardService wires the production
// WireGuard host. The host owns:
//   - the durable FileCatalog at catalogDir
//   - the IPRouteRunner (kernel adapter) bound to /sbin/ip
//   - the LocalFilesystem bound to configDir (renders the
//     protected client .conf there)
//   - the identity Service for the ConfigureNetwork
//     authorisation gate
//
// DV04-WG (production-path contract): the previous
// code path had no Agent-side WireGuard host at all;
// the Agent IPC returned 404 on every /agent/v1/wireguard
// request and the duck-api binary could not mutate any
// WireGuard state through the canonical public surface.
// The host now exposes the kernel adapter + the durable
// catalog so a real WireGuard tunnel can be brought up
// through public API → IPC → kernel.
func enableWireguardService(catalogDir, configDir string, access identityAccess, secrets *agent.VaultLifecycle) (*agent.WireguardHost, error) {
	if catalogDir == "" {
		return nil, errors.New("wireguard: durable catalog directory is required")
	}
	if configDir == "" {
		return nil, errors.New("wireguard: persisted-config directory is required")
	}
	if access == nil {
		return nil, errors.New("wireguard: identity service is required")
	}
	if secrets == nil {
		return nil, errors.New("wireguard: protected vault is required")
	}
	cat, err := wireguard.OpenFileCatalog(catalogDir)
	if err != nil {
		return nil, fmt.Errorf("wireguard: open catalog: %w", err)
	}
	adapter := &wireguard.KernelAdapter{
		Resolver: secrets.WireguardResolver(),
		// B-005 (BETA.2): the agent runs with empty
		// CapabilityBoundingSet and NoNewPrivileges=yes.
		// Runner is kept for the (test-only) Runner-based
		// code path; the production path goes through
		// Typer which talks to the duck-wg-launcher
		// privileged service.
		Runner:  wireguard.IPRouteRunner{Binary: "/sbin/ip"},
		Typer:   wireguard.NewLauncherClient(),
		Files:   wireguard.LocalFilesystem{Dir: configDir},
		Catalog: cat,
	}
	api := &wireguard.API{
		Access:  access,
		Catalog: cat,
		Adapter: adapter,
		Intents: cat,
		Prefix:  "/wireguard/v1/",
	}
	observer := objectlisters.CatalogObserver("/wireguard/v1/objects/", access, api,
		objectlisters.NewWireguardServerLister(cat), objectlisters.NewWireguardPeerLister(cat))
	host := agent.NewWireguardHost(observer, access)
	// B-013 (BETA.2): the launchers declare After=duck-agent.service
	// (they wait on the Agent), so at boot the launcher sockets may not
	// exist yet when this one-shot startup reconciliation dials them. A
	// single failure left the WireGuard service disabled for the whole
	// boot. Retry the bounded reconciliation with backoff; each attempt
	// keeps its own 30s cap so startup latency stays bounded.
	reconcile := func(ctx context.Context) error {
		// F1: an interrupted mutation leaves a staged durable intent;
		// the kernel and catalog are restored to the captured
		// before-state before the regular reconcile runs. A failed
		// recovery keeps the intent staged and fails this attempt.
		if err := api.RecoverPendingIntents(ctx); err != nil {
			return err
		}
		return host.ReconcileServer(ctx, cat, adapter)
	}
	if err := reconcileWithBackoff(reconcile); err != nil {
		// Wrap the underlying op error: the launcher/ip(wg)
		// surfaces are already sanitized (no key bytes), and
		// an opaque message here makes startup reconciliation
		// failures undiagnosable on a deployed host.
		return nil, fmt.Errorf("wireguard: startup reconciliation failed: %w", err)
	}
	return host, nil
}

// reconcileBackoff is the inter-attempt sleep schedule of
// reconcileWithBackoff. Five attempts over ~20s cover a launcher that
// is still binding its socket while systemd walks the After= chain.
var reconcileBackoff = []time.Duration{0, 2 * time.Second, 4 * time.Second, 6 * time.Second, 8 * time.Second}

// reconcileWithBackoff runs fn once per schedule entry until it
// succeeds or the schedule is exhausted, returning the last error.
// Each attempt keeps its own 30s cap so startup latency stays bounded.
func reconcileWithBackoff(fn func(ctx context.Context) error) error {
	var last error
	for _, wait := range reconcileBackoff {
		if wait > 0 {
			time.Sleep(wait)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		last = fn(ctx)
		cancel()
		if last == nil {
			return nil
		}
	}
	return last
}

type identityAccess interface {
	Authorize(string, identity.Permission) (identity.User, error)
}

// enableXrayService wires the production Xray host.
// The host owns:
//   - the durable FileCatalog at catalogDir
//   - the runtime (xray.NewRuntime) bound to the
//     xray(8) binary at /tmp/duckos-test/xray/xray
//   - the xray.API which dispatches CRUD to the
//     catalog and applies the rendered config through
//     the runtime on every successful mutation
//   - the identity Access for the ConfigureNetwork
//     authorisation gate
//
// DV04-XRAY (production-path contract): the previous
// code path had no Agent-side Xray host at all; the
// Agent IPC returned 404 on every /agent/v1/xray
// request and the duck-api binary could not mutate any
// Xray state through the canonical public surface.
// The host now exposes the runtime + the durable
// catalog so a real Xray daemon can be brought up
// through public API -> IPC -> kernel.
// enableXrayCenter builds the Xray Center loopback surface with
// durable stores under <catalogDir>/center. Failure returns an
// error and the xray API runs WITHOUT the center (the loopback
// reports center_unavailable) — degradation is honest, never fatal.
func enableXrayCenter(catalogDir string, access identityAccess, cat *xray.FileCatalog, secrets *agent.VaultLifecycle) (http.Handler, *persist.File[[]xray.Policy], error) {
	storeDir := filepath.Join(catalogDir, "center")
	groupFile, err := persist.Open[[]subscription.Group](storeDir, "groups.json")
	if err != nil {
		return nil, nil, err
	}
	tokenFile, err := persist.Open[[]subscription.TokenRecord](storeDir, "tokens.json")
	if err != nil {
		return nil, nil, err
	}
	policyFile, err := persist.Open[[]xray.Policy](storeDir, "policies.json")
	if err != nil {
		return nil, nil, err
	}
	eventFile, err := persist.Open[[]xray.Event](storeDir, "events.json")
	if err != nil {
		return nil, nil, err
	}

	// UQ-02 + AUD-04: ONE atomic durable snapshot for the whole
	// node-security domain behind a durable migration boundary. The
	// legacy two-file layout is migrated exactly once (validated,
	// transactionally committed, boundary marker committed); a lost
	// or corrupt post-migration snapshot fails CLOSED — legacy
	// records are quarantined evidence and are never reactivated.
	stateFile, err := nodestate.EnsureMigrated(storeDir)
	if err != nil {
		return nil, nil, fmt.Errorf("xray center: %w", err)
	}
	nodeMgr := xnode.NewManager(xnode.NewNodeHTTPAdapter())
	// Security durability: the hook commits the whole registry
	// state atomically and reports the commit phase; the manager
	// fails the operation on NOT_COMMITTED and enters the degraded
	// fail-closed mode on COMMIT_UNCERTAIN.
	nodeMgr.SetPersist(func(st xnode.DurableState) (xnode.CommitResult, error) {
		out, err := stateFile.Update(func(cur *xnode.DurableState) { *cur = st })
		return xnode.CommitResult{Uncertain: out == persist.CommitUncertain}, err
	})
	nodeMgr.LoadState(stateFile.Get())

	groups := subscription.NewGroupStore()
	groups.SetPersist(func(gs []subscription.Group) (persist.CommitOutcome, error) {
		return groupFile.Update(func(cur *[]subscription.Group) { *cur = gs })
	})
	groups.LoadGroups(groupFile.Get())

	tokens := subscription.NewTokenStore()
	tokens.SetPersist(func(recs []subscription.TokenRecord) (persist.CommitOutcome, error) {
		return tokenFile.Update(func(cur *[]subscription.TokenRecord) { *cur = recs })
	})
	tokens.LoadRecords(tokenFile.Get())

	events := xray.NewEventLog()
	events.SetPersist(func(evts []xray.Event) error {
		// Advisory diagnostics: best-effort persistence, failures
		// are logged but never block the event flow.
		_, err := eventFile.Update(func(cur *[]xray.Event) { *cur = evts })
		return err
	})
	for _, e := range eventFile.Get() {
		_ = events.Record(e)
	}

	var resolver xray.Resolver
	if secrets != nil {
		resolver = secrets.XrayResolver()
	}
	render := center.BuildRenderer(center.RendererOptions{
		Catalog:    cat,
		Groups:     groups,
		Resolver:   resolver,
		CtxTimeout: 5 * time.Second,
	})
	accountant := xray.NewAccountant(4096, nil)
	quotaEngine := xray.NewEngine(xray.NewUsageHistory())
	diag := &xray.Diagnostician{
		Servers: func() []xray.Server { s, _ := cat.ListServers(context.Background()); return s },
		Users: func() []xray.User {
			servers, _ := cat.ListServers(context.Background())
			var all []xray.User
			for _, srv := range servers {
				us, _ := cat.ListUsers(context.Background(), srv.ID)
				all = append(all, us...)
			}
			return all
		},
		Events:     events,
		StaleStats: accountant.LastCollection,
	}
	enforcer := &xray.Enforcer{
		Accountant: accountant,
		Engine:     quotaEngine,
		Events:     events,
		Collect:    xray.NewSubprocessStatsCollector(xray.StatsCollectorOptions{}),
	}
	// Bounded enforcement round each minute; a failed round marks
	// stats stale and is logged, never fabricated.
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_, _ = enforcer.Round(ctx)
		for range ticker.C {
			rctx, rcancel := context.WithTimeout(context.Background(), 30*time.Second)
			_, _ = enforcer.Round(rctx)
			rcancel()
		}
	}()

	handler := &center.Handler{
		Access: access,
		Prefix: "center/",
		// B4-03: bounded node-auth admission wired in production.
		NodeAuthRate: nodeAuthLimiter(),
		Nodes:        nodeMgr,
		Groups:       groups,
		Tokens:       tokens,
		Policies:     policyFile,
		// AUD-01: the storage status and reconciliation surface is
		// wired into the INSTALLED agent, so degraded storage is
		// observable and recoverable through the authenticated API.
		StorageStatus: func() map[string]string {
			out := map[string]string{}
			if d := cat.Degraded(); d != "" {
				out["xray-catalog"] = d
			}
			if d := nodeMgr.Degraded(); d != "" {
				out["nodes"] = d
			}
			if d := tokens.Degraded(); d != "" {
				out["delivery-tokens"] = d
			}
			if d := groups.Degraded(); d != "" {
				out["groups"] = d
			}
			return out
		},
		ReconcileStorage: func() (string, error) {
			if err := cat.ReconcileStorage(); err != nil {
				return "", err
			}
			// R-03: reconciliation reads AUTHORITATIVE storage —
			// each durable file is re-read from DISK (not from the
			// in-memory mirror) before the merge; an unreadable or
			// corrupt snapshot keeps the domain degraded instead of
			// reconciling against unknown state.
			if err := stateFile.Reload(); err != nil {
				return "", fmt.Errorf("xnode: authoritative snapshot unreadable; staying degraded: %w", err)
			}
			r1, err := nodeMgr.ReconcileStorage(stateFile.Get())
			if err != nil {
				return "", err
			}
			tokenFile, terr := persist.Open[[]subscription.TokenRecord](storeDir, "tokens.json")
			if terr != nil {
				return "", terr
			}
			if rerr := tokenFile.Reload(); rerr != nil {
				return "", fmt.Errorf("delivery tokens: authoritative snapshot unreadable; staying degraded: %w", rerr)
			}
			groupFile2, gerr := persist.Open[[]subscription.Group](storeDir, "groups.json")
			if gerr != nil {
				return "", gerr
			}
			if rerr := groupFile2.Reload(); rerr != nil {
				return "", fmt.Errorf("groups: authoritative snapshot unreadable; staying degraded: %w", rerr)
			}
			r2 := tokens.Reconcile(tokenFile.Get())
			r3 := groups.Reconcile(groupFile2.Get())
			return r1 + "; " + r2 + "; " + r3, nil
		},
		// AUD-07: authoritative delivery-token validation for the
		// public delivery daemon (restricted principal).
		DeliveryValidate: func(token string) (string, bool) {
			if rec, ok := tokens.Lookup(token); ok {
				return rec.SubID, true
			}
			return "", false
		},
		Stats: func() (map[string]uint64, time.Time, bool) {
			at, stale := accountant.LastCollection()
			return accountant.Ledger(), at, stale
		},
		Render:   render,
		Events:   events,
		Diagnose: diag.Diagnose,
		Export: func(includeSecrets bool) (xray.Backup, error) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			servers, err := cat.ListServers(ctx)
			if err != nil {
				return xray.Backup{}, err
			}
			var users []xray.User
			for _, srv := range servers {
				us, err := cat.ListUsers(ctx, srv.ID)
				if err != nil {
					return xray.Backup{}, err
				}
				users = append(users, us...)
			}
			profiles, err := cat.ListProfiles(ctx)
			if err != nil {
				return xray.Backup{}, err
			}
			subs, err := cat.ListSubscriptions(ctx)
			if err != nil {
				return xray.Backup{}, err
			}
			return xray.Export(servers, users, profiles, subs,
				xray.ExportOptions{IncludeSecrets: includeSecrets, Producer: "duck-agent"})
		},
	}
	return handler, policyFile, nil
}

// nodeAuthLimiter returns a bounded per-peer fixed-window limiter
// for the node-auth endpoints (B4-03): 60 attempts/min/peer, hard
// cap on tracked peers. The key is the stable source HOST: the
// ephemeral source port is stripped so port churn cannot mint a
// fresh budget, and spoofable forwarded headers are never trusted.
func nodeAuthLimiter() func(string) bool {
	var mu sync.Mutex
	hits := map[string]int{}
	var windowStart time.Time
	return func(peer string) bool {
		if host, _, err := net.SplitHostPort(peer); err == nil {
			peer = host
		}
		mu.Lock()
		defer mu.Unlock()
		now := time.Now()
		if now.Sub(windowStart) >= time.Minute {
			windowStart = now
			hits = map[string]int{}
		}
		if len(hits) >= 4096 {
			if _, ok := hits[peer]; !ok {
				return false
			}
		}
		hits[peer]++
		return hits[peer] <= 60
	}
}

func enableXrayService(catalogDir string, access identityAccess, secrets *agent.VaultLifecycle,
	nodeControlListen, nodeControlCert, nodeControlKey string) (*agent.XrayHost, error) {
	if catalogDir == "" {
		return nil, errors.New("xray: durable catalog directory is required")
	}
	if access == nil {
		return nil, errors.New("xray: identity service is required")
	}
	cat, err := xray.OpenFileCatalog(catalogDir)
	if err != nil {
		return nil, fmt.Errorf("xray: open catalog: %w", err)
	}
	rt, err := xray.NewRuntime()
	if err != nil {
		return nil, fmt.Errorf("xray: open runtime: %w", err)
	}
	// Bind the vault-backed resolver so Apply can materialize
	// TLS cert/key files and inline REALITY keys + short ids.
	// Without this, xray -test fails on placeholder strings
	// and missing cert files, and the runtime surfaces
	// ErrConfig rather than bringing the daemon up.
	if secrets != nil {
		rt.SetResolver(secrets.XrayResolver())
	}
	api := &xray.API{
		Access:     access,
		Catalog:    cat,
		Apply:      rt.ApplyWith,
		FailClosed: rt.Stop,
		Prefix:     "/xray/v1/",
	}
	// Xray Center: durable node registry, subscription groups,
	// delivery tokens, routing policies, quota enforcement and
	// diagnostics under /xray/v1/center/*.
	var centerPolicies *persist.File[[]xray.Policy]
	if centerHandler, policyFile, err := enableXrayCenter(catalogDir, access, cat, secrets); err == nil {
		api.Center = centerHandler
		centerPolicies = policyFile
	} else {
		log.Printf("xray center disabled: %v", err)
	}
	// NODE ROLE control listener: DISABLED by default. Enabled only
	// when an explicit listen address AND a provisioned TLS
	// certificate/key are configured — a public control listener is
	// never exposed implicitly, and a listener without credentials
	// refuses to start.
	if nodeControlListen != "" {
		if err := enableNodeControlListener(nodeControlListen, nodeControlCert, nodeControlKey, catalogDir, rt); err != nil {
			log.Printf("node control listener disabled: %v", err)
		}
	}
	observer := objectlisters.CatalogObserver("/xray/v1/objects/", access, api,
		objectlisters.NewXrayServerLister(cat), objectlisters.NewXrayUserLister(cat),
		objectlisters.NewXrayProfileLister(cat), objectlisters.NewXraySubscriptionLister(cat))
	host := agent.NewXrayHost(observer, access, rt)
	host.Catalog = cat
	if centerPolicies != nil {
		pf := centerPolicies
		host.Policies = func(context.Context) ([]xray.Policy, error) {
			return pf.Get(), nil
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := host.Reconcile(ctx, cat, rt); err != nil {
		_ = rt.Stop()
		return nil, errors.New("xray: startup reconciliation failed")
	}
	return host, nil
}

// enableSpeedLabService wires the production Speed Lab
// host. The Host wraps the bounded Manager; the Linux
// collector refuses every probe unless the operator provided
// an explicit allow-list. Empty allow-list is the safe default.
func enableSpeedLabService(catalogDir, allowHosts string, access identityAccess) (*agent.SpeedLabHost, error) {
	if access == nil {
		return nil, errors.New("speedlab: identity service is required")
	}
	if catalogDir == "" {
		return nil, errors.New("speedlab: durable catalog directory is required")
	}
	allowList := splitCSV(allowHosts)
	// empty allow-list is the safe default — refuse every probe.
	// A non-empty list opens the SSRF gate to those hosts.
	linux := speedlab.NewLinuxHost(speedlab.RuntimeConfig{
		AllowedHosts:  allowList,
		AllowLoopback: false,
		AllowPrivate:  false,
		DialTimeout:   3 * time.Second,
		TotalTimeout:  speedlab.MaxDuration,
		UserAgent:     "DuckOS-SpeedLab/1.0",
	})
	// The Manager is the in-process store + concurrency gate.
	mgr := speedlab.NewManager(linux)
	// B-012: completed collector goroutines must release their
	// concurrency slot and publish their terminal summary; the
	// Manager's Finalize is the single terminal sink.
	linux.Finalize = mgr.Finalize
	host := agent.NewSpeedLabHost(mgr, access)
	return host, nil
}

// enableUPnPService wires the production UPnP / NAT-PMP /
// PCP host. The runtime stays OFF by default; the
// NftablesBackend is the only path that mutates firewall
// state, and it always writes through the dedicated
// `inet duckos_upnp` table.
//
// When `nft` is missing the wiring selects the production
// UnavailableBackend — NOT the test-only fixture, which is
// strictly package-private. The runtime stays consistent and
// the public API renders a clean "backend unavailable"
// state instead of fake success; every Add / EnableNetwork
// returns ErrBackendUnavailable and the Manager state is
// rolled back. A separate test
// (TestProductionUPnPWiringNeverSelectsFixture) fails the
// build if the fixture is ever referenced from production
// wiring again.
func enableUPnPService(access identityAccess) (*agent.UPnPHost, error) {
	if access == nil {
		return nil, errors.New("upnp: identity service is required")
	}
	mgr := upnp.NewManager()
	// Load the B-008 TrustedLANRegistry. The registry owns
	// the persistent trust list keyed by stable DuckOS
	// network refs. The agent's UPnPHost enforces the
	// registry's role check before the runtime / backend
	// admit iface, so a reboot or restart always re-seeds
	// the backend from the persisted registry rather than
	// starting blank.
	registry, err := upnp.LoadTrustedLANRegistry("/var/lib/duckos-agent/upnp-trust.json", time.Now)
	if err != nil {
		return nil, fmt.Errorf("upnp: load trust registry: %w", err)
	}
	// Build the bounded enrollment view the registry consumes
	// from the Agent's existing network enrollment document.
	// Management / WAN / LAN roles are read once at boot; the
	// registry re-checks them on every Trust call so a
	// rename / role flip is reflected immediately.
	enrollment := upnpEnrollmentSnapshot("/var/lib/duckos-agent")
	var backend upnp.NetworkBackend
	if b, err := upnp.NewNftablesBackend(""); err == nil {
		backend = b
		log.Print("upnp: nftables backend wired through the privileged nft launcher")
	} else {
		// NewNftablesBackend no longer fails on a not-yet-ready
		// launcher (F5): a construction failure here means the
		// staging directory is unusable, which is permanent.
		backend = upnp.NewUnavailableBackend(
			"nft-backend-unavailable",
			err.Error(),
		)
		log.Printf("upnp: nftables staging unavailable (%v); runtime is wired to UnavailableBackend so the UI shows 'backend unavailable'", err)
	}
	// Boot restore: seed the backend's trusted-iface list
	// from the registry's resolved kernel names. The
	// registry's assertLANRole has already passed for these
	// refs at Trust() time; we re-run it here so a stale
	// role flip (LAN -> management) does not survive a
	// reboot into the trusted set.
	for _, ref := range registry.Trusted() {
		if err := registry.AssertLANRoleOrRevoke(ref, enrollment); err != nil {
			log.Printf("upnp: ref %q lost role at boot (%v); revoking", ref, err)
			continue
		}
		iface, ok := registry.ResolvedInterfaces(enrollment)[ref]
		if !ok {
			log.Printf("upnp: ref %q has no live kernel name; skipping boot trust", ref)
			continue
		}
		backend.TrustIface(iface)
		log.Printf("upnp: boot-trust %s -> %s", ref, iface)
	}
	rt := upnp.NewRuntime(mgr, backend)
	go rt.Start(context.Background())
	host := agent.NewUPnPHost(rt, access, registry, enrollment)
	// beta.3: attach the protocol frontends (SSDP responder,
	// NAT-PMP/PCP UDP listeners, IGD control). The listener
	// layer is disabled until an operator enables a trusted
	// network through the API; ReconcileEnabled is re-run on
	// every enable/disable through UPnPHost.
	fe := frontend.NewFrontends(
		frontend.NewServer(frontend.DefaultLimits(), nil, rt),
		rt,
		func(ref string) (string, bool) {
			iface, ok := registry.ResolvedInterfaces(enrollment)[ref]
			return iface, ok
		},
	)
	host.AttachFrontends(fe)
	return host, nil
}

// upnpEnrollmentSnapshot loads the Agent's enrollment.json
// and projects it into the bounded view upnp.EnrollmentSnapshot.
// A missing / corrupt enrollment leaves Interfaces empty so
// every Trust attempt is rejected as ErrNotTrusted — the
// safe default.
//
// network.PhysicalBinding has no role field — the registry
// needs role = "lan" for non-management physicals — so we
// derive it from ExternallyManaged. Management is set
// true when the binding is externally managed; role is
// set to "lan" for the rest. WAN physicals do not exist
// in the production enrollment format (the management NIC
// IS the WAN), so role "wan" never appears here. The
// registry still admits "wan" roles structurally; a
// future WAN-physical enrollment would set Role="wan"
// upstream and the registry would reject it as
// ErrWANRejected.
func upnpEnrollmentSnapshot(dir string) upnp.EnrollmentSnapshot {
	enr, err := network.ReadEnrollment(dir)
	if err != nil {
		log.Printf("upnp: enrollment unavailable (%v); Trust will refuse every ref", err)
		return upnp.EnrollmentSnapshot{}
	}
	out := upnp.EnrollmentSnapshot{Interfaces: make([]upnp.EnrollmentInterface, 0, len(enr.Physical))}
	for _, b := range enr.Physical {
		role := "lan"
		if b.ExternallyManaged {
			role = "lan"
		}
		out.Interfaces = append(out.Interfaces, upnp.EnrollmentInterface{
			ID:         b.ID,
			Name:       b.Name,
			Role:       role,
			Management: b.ExternallyManaged,
		})
	}
	return out
}

// enableWakeService wires the production Wake-on-LAN host.
// The manager enforces a 5-sends/sec rate cap and the IPC
// always reports PACKET_SENT (never DEVICE_ONLINE) so the
// public API cannot mislead the operator.
func enableWakeService(access identityAccess) (*agent.WakeHost, error) {
	if access == nil {
		return nil, errors.New("wake: identity service is required")
	}
	return agent.NewWakeHost(wake.NewManager(), access), nil
}

// splitCSV is a tiny CSV parser that trims spaces and drops
// empty entries.
func splitCSV(s string) []string {
	if s == "" {
		return nil
	}
	out := []string{}
	start := 0
	for i := 0; i <= len(s); i++ {
		if i == len(s) || s[i] == ',' {
			tok := s[start:i]
			// trim spaces
			for len(tok) > 0 && (tok[0] == ' ' || tok[0] == '\t') {
				tok = tok[1:]
			}
			for len(tok) > 0 && (tok[len(tok)-1] == ' ' || tok[len(tok)-1] == '\t') {
				tok = tok[:len(tok)-1]
			}
			if tok != "" {
				out = append(out, tok)
			}
			start = i + 1
		}
	}
	return out
}

// enableFRRService wires the production DV09 path:
// public API -> Engine -> Agent IPC -> FRRHost ->
// frr.Runtime -> zebra/bgpd/vtysh. Failure to build the
// runtime disables the IPC route so callers receive
// frr_unavailable instead of fake success.
func enableFRRService(netns, pathspace, stateDir string, access agent.UPnPAccess) (*agent.FRRHost, error) {
	if pathspace == "" {
		return nil, errors.New("frr: pathspace is required")
	}
	manager, err := frr.OpenManager(stateDir, time.Now)
	if err != nil {
		return nil, err
	}
	rt, err := frr.NewRuntime(netns, pathspace, manager)
	if err != nil {
		return nil, err
	}
	host := agent.NewFRRHost(rt, access)
	// Transactional Safe Apply is mandatory: without the durable
	// journal + recovery controller the mutation surface stays
	// refused (fail-closed).
	tx, err := agent.OpenFRRTransaction(rt, stateDir)
	if err != nil {
		rt.Stop()
		return nil, err
	}
	host.SetTransaction(tx)
	return host, nil
}

// enableBackupRestoreService wires the production
// restore executor (DV08 production-path). The Agent
// owns the durable JournalStore; the host wraps the
// Executor + JournalStore so the public
// /api/v1/backup/restore route reaches a real
// validate -> snapshot -> apply -> commit lifecycle.
//
// An empty journalDir disables the host (the public
// route returns 503). The Agent composition root
// never invents a default journal dir; the operator
// must opt in via --backup-journal-dir.
func enableBackupRestoreService(journalDir, backupRoot, liveRoot string) *agent.BackupRestoreHost {
	if journalDir == "" {
		return nil
	}
	store, err := backup.OpenJournalStore(journalDir)
	if err != nil {
		log.Printf("backup restore service disabled: journal dir %q: %v", journalDir, err)
		return nil
	}
	exec, err := backup.NewExecutor(store)
	if err != nil {
		log.Printf("backup restore service disabled: executor init: %v", err)
		return nil
	}
	host := agent.NewBackupRestoreHost(exec, store)
	if err := host.SetTrustedRoots(backupRoot, liveRoot); err != nil {
		log.Printf("backup restore service disabled: trusted roots: %v", err)
		return nil
	}
	return host
}

// enableNodeControlListener starts the NODE-ROLE HTTPS control
// listener: the persistent node identity (node-identity.json) is
// authoritative, pushed Xray JSON flows through the SAME runtime
// safe-apply path as local management, and TLS is mandatory with an
// explicitly provisioned certificate. Fail-fast on a listener
// without credentials: a silently insecure control channel is worse
// than no node role.
func enableNodeControlListener(listen, certPath, keyPath, catalogDir string, rt *xray.Runtime) error {
	if certPath == "" || keyPath == "" {
		return errors.New("node-control-cert and node-control-key are required when node-control-listen is set")
	}
	if _, err := tls.LoadX509KeyPair(certPath, keyPath); err != nil {
		return fmt.Errorf("provisioned TLS pair unusable: %w", err)
	}
	identity, err := xnode.OpenNodeIdentity(filepath.Join(catalogDir, "center", "node-self"))
	if err != nil {
		return err
	}
	srv := xnode.NewNodeServer(nil, func(config []byte) error {
		// The coordinator pushes a FULLY RESOLVED configuration; it
		// flows through the same validate → stage → swap → rollback
		// runtime path as local management. Secret materialization
		// is the node's own vault concern and stays local.
		var cfg xray.Config
		if err := json.Unmarshal(config, &cfg); err != nil {
			return fmt.Errorf("pushed config is not valid Xray JSON: %w", err)
		}
		return rt.Apply(context.Background(), cfg)
	}, func() xnode.NodeInfo {
		return xnode.NodeInfo{
			Name:         "self",
			Version:      "26.3.27",
			Capabilities: []string{"vless", "vmess", "trojan", "shadowsocks", "socks", "http", "reality", "tls"},
		}
	})
	srv.Identity = identity
	httpSrv := &http.Server{
		Addr:         listen,
		Handler:      srv,
		ReadTimeout:  35 * time.Second,
		WriteTimeout: 35 * time.Second,
		IdleTimeout:  60 * time.Second,
	}
	go func() {
		log.Printf("node control listener serving on %s", listen)
		if err := httpSrv.ListenAndServeTLS(certPath, keyPath); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("node control listener stopped: %v", err)
		}
	}()
	return nil
}

func routerSecrets(vault *agent.VaultLifecycle) xray.RouterSecrets {
	if vault == nil {
		return nil
	}
	return vault.RouterSecretResolver()
}

// backupRestoreExecutorFor builds a standalone journal+executor for
// the envelope restore path (separate journal from the DV08 file
// restore service).
func backupRestoreExecutorFor(agentDir string) agent.RestoreExecutor {
	store, err := backup.OpenJournalStore(agentDir + "/backup-journal")
	if err != nil {
		return nil
	}
	exec, err := backup.NewExecutor(store)
	if err != nil {
		return nil
	}
	return exec
}

// upgradeKeyList loads the operator key file; an empty or unreadable
// list returns nil and the envelope host refuses imports.
func upgradeKeyList(path string) []ed25519.PublicKey {
	if path == "" {
		return nil
	}
	keys, err := loadUpgradeKeys(path)
	if err != nil {
		return nil
	}
	return keys
}

// sdwanQualitySource adapts the MultiWANHost recorded-probe ring to
// the SD-WAN quality source. A nil host provides no evidence.
type sdwanQualitySource struct{ host *agent.MultiWANHost }

func (s sdwanQualitySource) ProbeQuality() map[string]multiwan.ProbeQuality {
	if s.host == nil {
		return nil
	}
	return s.host.ProbeQuality()
}

// multiwanHealthSource adapts MemberHealth to the SD-WAN health
// source.
type multiwanHealthSource struct{ host *agent.MultiWANHost }

func (m multiwanHealthSource) Health(_ context.Context) (map[string]string, error) {
	return m.host.MemberHealth(), nil
}

// ddnsSecrets adapts the vault lifecycle to the DDNS credential
// source.
type ddnsSecrets struct{ lifecycle *agent.VaultLifecycle }

func (d ddnsSecrets) Resolve(ctx context.Context, refJSON string) ([]byte, error) {
	if d.lifecycle == nil {
		return nil, errors.New("vault is not wired")
	}
	var ref vault.Reference
	if err := json.Unmarshal([]byte(refJSON), &ref); err != nil {
		return nil, errors.New("ddns: credential reference is not a vault reference")
	}
	return d.lifecycle.Resolver().Resolve(ctx, ref)
}

// socketActivatedListeners returns listeners passed by systemd socket
// activation (LISTEN_FDS; fd 3..). The agent holds no capabilities, so
// privileged ports can only arrive this way.
func socketActivatedListeners() []net.Listener {
	pid, err := strconv.Atoi(os.Getenv("LISTEN_PID"))
	if err != nil || pid != os.Getpid() {
		return nil
	}
	n, err := strconv.Atoi(os.Getenv("LISTEN_FDS"))
	if err != nil || n <= 0 {
		return nil
	}
	const listenFdsStart = 3
	out := make([]net.Listener, 0, n)
	for i := 0; i < n; i++ {
		file := os.NewFile(uintptr(listenFdsStart+i), "acme-alpn")
		if file == nil {
			continue
		}
		if ln, err := net.FileListener(file); err == nil {
			out = append(out, ln)
		}
	}
	return out
}
