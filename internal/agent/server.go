package agent

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/CrazyDuckLab/DuckOS/internal/dhcpsnoop"
	"github.com/CrazyDuckLab/DuckOS/internal/firstrun"
	"github.com/CrazyDuckLab/DuckOS/internal/identity"
	"github.com/CrazyDuckLab/DuckOS/internal/lifecycle"
	"github.com/CrazyDuckLab/DuckOS/internal/model"
	"github.com/CrazyDuckLab/DuckOS/internal/network"
	"net/http"
	"strings"
	"time"
)

const OverviewPath = "/agent/v1/overview"

type Observer interface {
	Overview(context.Context) (model.Overview, error)
}
type Handler struct {
	observer         Observer
	doctor           DoctorObserver
	topology         TopologyObserver
	multiwan         MultiWANObserver
	sdwan            *SDWANHost
	ddns             *DDNSHost
	explain          *ExplainHost
	timeHost         *ChronyHost
	diagRun          *DiagJobRunnerHost
	netToolsExternal *ExternalTunnelsHost
	nettools         *NetToolsHost
	radius           *RadiusHost
	intca            *IntCAHost
	acme             *AcmeHost
	portsec          *PortSecurityHost
	dhcpsnoop        *DhcpSnoopHost
	ipv6pd           *Ipv6pdHost
	acceptanceAccess UPnPAccess
	// upgradeAccess re-authorizes every upgrade mutation against
	// ManageUpdates at the agent boundary (CA-004). Nil keeps the
	// surface fail-closed.
	upgradeAccess UPnPAccess
	// qosAccess re-authorizes QoS IPC calls at the agent boundary:
	// reads against Observe, apply/rollback against ConfigureNetwork.
	// Nil keeps the surface fail-closed.
	qosAccess UPnPAccess
	// networkAccess re-authorizes the network mutation operations
	// (apply/confirm/rollback/cancel-admission) at the agent boundary
	// against ConfigureNetwork. Nil keeps every network mutation
	// fail-closed.
	networkAccess UPnPAccess
	// vxlan is the VXLAN dataplane host (CA-008). Nil keeps the
	// surface fail-closed (503).
	vxlan           *VxlanHost
	webhooks        *WebhookHost
	qos             QoSObservable
	ups             UPSObservable
	migrator        MigrateObservable
	sitesHost       SitesObservable
	wifiHost        WifiObservable
	wifiApply       *WifiApplyService
	readiness       ReadinessObserver
	provenance      ProvenanceObserver
	firstrun        FirstRunObserver
	diagjobs        DiagJobObserver
	upgrade         UpgradeObserver
	backup          BackupObserver
	backupExport    *BackupExportHost
	envelopeRestore *EnvelopeRestoreHost
	portalApply     *PortalApplyService
	restore         interface {
		ServeRestore(http.ResponseWriter, *http.Request)
	}
	anycast       *AnycastHost
	ztp           *ZTPHost
	linuxObjs     *LinuxObjectsHost
	wireguard     *WireguardHost
	xray          *XrayHost
	vault         *VaultHost
	speedlab      *SpeedLabHost
	upnp          *UPnPHost
	wake          *WakeHost
	dhcp          *DhcpHost
	capabilities  *CapabilityProber
	firewall      *FirewallHost
	fwrulesH      *FirewallRulesService
	wan           *WanHost
	frr           *FRRHost
	slots         chan struct{}
	historyH      *HistoryHost
	portal        *PortalHost
	modems        ModemRunner
	modemHost     any
	modemAccess   UPnPAccess
	cellularApply *CellularApplyService
	hotel         *HotelHost
	watchdogH     *WatchdogHost
	network       *NetworkService
}

func NewHandler(observer Observer) *Handler {
	return &Handler{observer: observer, slots: make(chan struct{}, 2)}
}

// EnableDoctor registers the Doctor source. The handler keeps a
// separate reference so an Observer that does not implement the
// DoctorObserver interface can still serve the Doctor endpoint
// when a privileged Agent has its own Doctor host.
func (h *Handler) EnableDoctor(host DoctorObserver) {
	h.doctor = host
}

// EnableTopology registers the Topology host. The handler keeps a
// separate reference so a non-Topology Observer can still serve
// the topology endpoint through a dedicated host.
func (h *Handler) EnableTopology(host TopologyObserver) {
	h.topology = host
}

// EnableMultiWAN registers the MultiWAN host. The handler keeps
// a separate reference so a non-MultiWAN Observer can still
// serve the multi-WAN endpoint through a dedicated host.
func (h *Handler) EnableMultiWAN(host MultiWANObserver) {
	h.multiwan = host
}

// EnableSDWAN registers the SD-WAN scoring host over the live
// recorded probes. Nil keeps the surface unavailable.
func (h *Handler) EnableSDWAN(host *SDWANHost) {
	h.sdwan = host
}

// EnableDDNS registers the DDNS control host. Nil keeps the surface
// unavailable.
func (h *Handler) EnableDDNS(host *DDNSHost) {
	h.ddns = host
}

// EnableExplain registers the explain-why host. Nil keeps the surface
// unavailable.
func (h *Handler) EnableExplain(host *ExplainHost) {
	h.explain = host
}

// EnableTime registers the chrony/time host. Nil keeps the surface
// unavailable.
func (h *Handler) EnableTime(host *ChronyHost) {
	h.timeHost = host
}

// EnableDiagJobRunner registers the diagnostics job producer. The
// read-only listing stays on the original diagjobs route.
func (h *Handler) EnableDiagJobRunner(host *DiagJobRunnerHost) {
	h.diagRun = host
}

// EnableNetTools registers the bounded network-tools host.
func (h *Handler) EnableNetTools(host *NetToolsHost) {
	h.nettools = host
}

// EnableExternalTunnels registers the external tunnel detection host.
func (h *Handler) EnableExternalTunnels(host *ExternalTunnelsHost) {
	h.netToolsExternal = host
}

// ServeExternalTunnels delegates to the external tunnels host.
func (h *Handler) ServeExternalTunnels(w http.ResponseWriter, r *http.Request) {
	if h.netToolsExternal == nil {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		problem(w, 503, "external_tunnels_unavailable")
		return
	}
	h.netToolsExternal.ServeExternalTunnels(w, r)
}

// EnableWebhooks registers the signed-webhook registry host.
func (h *Handler) EnableWebhooks(host *WebhookHost) {
	h.webhooks = host
}

// EnableRadius registers the AAA host.
func (h *Handler) EnableRadius(host *RadiusHost) {
	h.radius = host
}

// EnableIntCA registers the internal PKI registry host.
func (h *Handler) EnableIntCA(host *IntCAHost) {
	h.intca = host
}

// EnableAcme registers the ACME certificates host.
func (h *Handler) EnableAcme(host *AcmeHost) {
	h.acme = host
}

// EnablePortSecurity registers the port-security host (P012).
func (h *Handler) EnablePortSecurity(host *PortSecurityHost) {
	h.portsec = host
}

// EnableDhcpSnoop registers the DHCP snooping / DAI enforcement host.
func (h *Handler) EnableDhcpSnoop(host *DhcpSnoopHost) {
	h.dhcpsnoop = host
}

// EnableIpv6pd registers the Prefix Delegation host.
func (h *Handler) EnableIpv6pd(host *Ipv6pdHost) {
	h.ipv6pd = host
}

// EnableAcceptanceAccess wires the authorizer for acceptance runs.
func (h *Handler) EnableAcceptanceAccess(access UPnPAccess) {
	h.acceptanceAccess = access
}

// EnableQoS registers the QoS host. The host is
// both the read-only source and the apply/rollback
// surface; the handler keeps a single reference so
// the IPC paths share the same state.
func (h *Handler) EnableQoS(host QoSObservable) {
	h.qos = host
}

// EnableNetworkAccess wires the forwarded-identity authorizer for the
// network mutation surface (F3).
func (h *Handler) EnableNetworkAccess(access UPnPAccess) {
	h.networkAccess = access
}

// authorizeNetwork re-authorizes the forwarded operator identity
// against ConfigureNetwork before any network mutation is dispatched.
func (h *Handler) authorizeNetwork(w http.ResponseWriter, r *http.Request) bool {
	if h.networkAccess == nil {
		problem(w, 503, "network_unauthorized_surface")
		return false
	}
	v := r.Header.Get("Authorization")
	if len(v) < 7 || v[:7] != "Bearer " {
		problem(w, 401, "unauthorized")
		return false
	}
	if _, err := h.networkAccess.Authorize(v[7:], identity.ConfigureNetwork); err != nil {
		problem(w, 403, "forbidden")
		return false
	}
	return true
}

// EnableQoSAccess wires the forwarded-identity
// authorizer for the QoS surface: reads re-authorize
// against Observe, apply/rollback against
// ConfigureNetwork. A nil access keeps the surface
// fail-closed: every QoS IPC call answers 503.
func (h *Handler) EnableQoSAccess(access UPnPAccess) {
	h.qosAccess = access
}

// EnableUPS registers the UPS host. The host is
// the read-only source and the on-demand probe
// surface; the handler keeps a single reference
// so the IPC paths share the same state.
func (h *Handler) EnableUPS(host UPSObservable) {
	h.ups = host
}

// EnableMigrate registers the migration host.
// The migration surface is read-only: the
// analyser never executes the source commands
// and never mutates host state.
func (h *Handler) EnableMigrate(host MigrateObservable) {
	h.migrator = host
}

// EnableSites registers the sites host. The
// sites surface is read-only in the foundation;
// the Agent returns the bounded Topology, the
// per-site Health and the last probe timestamp.
func (h *Handler) EnableSites(host SitesObservable) {
	h.sitesHost = host
}

// EnableWifi registers the Wi-Fi host. The
// Wi-Fi surface is read-only in the foundation;
// the Agent returns the bounded Topology, the
// per-AP health, the host capability and the
// last probe timestamp.
func (h *Handler) EnableWifi(host WifiObservable) {
	h.wifiHost = host
}

// EnableWifiApply registers the journal-first radio apply service.
// When present, POST /agent/v1/wifi/apply admits a transaction
// instead of refusing, and the confirm/rollback verbs operate on the
// pending transaction.
func (h *Handler) EnableWifiApply(service *WifiApplyService) {
	h.wifiApply = service
}

// EnableReadiness registers the readiness host (G04 agent
// write side). The recorder is run by the agent composition
// root during boot; the host only exposes the recorded
// snapshot over IPC.
func (h *Handler) EnableReadiness(host ReadinessObserver) {
	h.readiness = host
}

// EnableProvenance registers the ownership/provenance
// host (G08). The host wraps the lifecycle graph so the
// same dependency/ownership/provenance model is shared
// across Agent, API and CLI.
func (h *Handler) EnableProvenance(host ProvenanceObserver) {
	h.provenance = host
}

// EnableFirstRun registers the first-run persistence
// host (G18). The host exposes the on-disk status over
// IPC so the API and CLI can render an honest pending /
// completed badge. Writes remain privileged.
func (h *Handler) EnableFirstRun(host FirstRunObserver) {
	h.firstrun = host
}

// EnableDiagJobs registers the contextual diagnostic job
// host (G19). The store is owned by the Agent composition
// root; the API and CLI consume the read-only IPC view.
func (h *Handler) EnableDiagJobs(host DiagJobObserver) {
	h.diagjobs = host
}

// EnableUpgrade registers the upgrade activation host
// (G16). The host exposes a read-only status over IPC so
// the API and CLI can render an honest current/staged/
// previous release view. Materialize / Activate remain
// Agent-privileged.
func (h *Handler) EnableUpgrade(host UpgradeObserver) {
	h.upgrade = host
}

// EnableUpgradeAccess wires the forwarded-identity authorizer for the
// upgrade mutation surface (CA-004). A nil access keeps the surface
// fail-closed: every mutation answers 503.
func (h *Handler) EnableUpgradeAccess(access UPnPAccess) {
	h.upgradeAccess = access
}

// authorizeUpgrade re-authorizes the forwarded operator identity
// against the exact upgrade permission (ManageUpdates) before any
// mutation is dispatched. The Engine forwards the operator's identity
// the same way the FRR proxy does; the bootstrap state (no enrolled
// identity service) never grants the mutation because the forwarded
// token authorizer refuses it.
func (h *Handler) authorizeUpgrade(w http.ResponseWriter, r *http.Request) bool {
	if h.upgradeAccess == nil {
		writeUpgradeProblem(w, 503, "upgrade_unauthorized_surface", "Upgrade surface has no authorizer wired.")
		return false
	}
	v := r.Header.Get("Authorization")
	if len(v) < 7 || v[:7] != "Bearer " {
		writeUpgradeProblem(w, 401, "unauthorized", "Upgrade mutations require a forwarded operator identity.")
		return false
	}
	if _, err := h.upgradeAccess.Authorize(v[7:], identity.ManageUpdates); err != nil {
		writeUpgradeProblem(w, 403, "forbidden", "The role does not permit upgrade operations.")
		return false
	}
	return true
}

// EnableVxlan wires the VXLAN dataplane host (CA-008): the host owns
// its own authorization and fail-closed transaction surface; a nil
// host keeps the IPC route an honest 503.
func (h *Handler) EnableVxlan(host *VxlanHost) {
	h.vxlan = host
}

// EnableBackup registers the portable/selective restore
// bridge (G17). The host exposes a read-only backup
// catalog + restore plan over IPC; actual restore
// execution remains Agent-privileged.
func (h *Handler) EnableBackup(host BackupObserver) {
	h.backup = host
}

// EnableBackupExport registers the production envelope export host.
// Without it POST /api/v1/backup stays an honest 501: the agent
// refuses to produce an unsigned or ad-hoc backup.
func (h *Handler) EnableBackupExport(host *BackupExportHost) {
	h.backupExport = host
}

// EnableEnvelopeRestore registers the signed-envelope restore host
// (import + executor-driven recovery).
func (h *Handler) EnableEnvelopeRestore(host *EnvelopeRestoreHost) {
	h.envelopeRestore = host
}

// EnableFRR registers the production FRR runtime
// (DV09 production-path). The host wraps a real
// *frr.Runtime + Manager so the public /api/v1/frr
// routes reach a real vtysh / zebra / bgpd over IPC.
// A nil host (no runtime wired) means the IPC route
// returns 503 frr_unavailable, never a fake 200.
func (h *Handler) EnableFRR(host *FRRHost) {
	h.frr = host
}

// EnableBackupRestore registers the production
// restore executor (DV08 production-path). The host
// wraps a real *backup.Executor + JournalStore so the
// public /api/v1/backup/restore route reaches a real
// validate -> snapshot -> apply -> commit lifecycle
// over IPC. A nil host (no executor wired) means the
// IPC route returns 503, never a fake 200.
func (h *Handler) EnableBackupRestore(host interface {
	ServeRestore(http.ResponseWriter, *http.Request)
}) {
	h.restore = host
}

// EnableAnycast registers the read-only anycast evidence
// view (G24 anycast). The host exposes the per-VIP
// evidence (desired, health, advertisement) over IPC.
// The privileged store stays in-process.
func (h *Handler) EnableAnycast(host AnycastSource) {
	h.anycast = NewAnycastHost(host)
}

// EnableZTP registers the ZTP redemption manager. The
// host exposes the bounded read view + Redeem surface
// so the dashboard can drive a bootstrap device.
func (h *Handler) EnableZTP(host ZTPSource) {
	h.ztp = NewZTPHost(host)
}

// EnableLinuxObjects registers the read-only Linux object source
// used by the public /api/v1/objects/{kind} listers. The Agent owns
// the runtime probes; the API/Engine consume only bounded object
// projections over Unix IPC.
func (h *Handler) EnableLinuxObjects(host *LinuxObjectsHost) {
	h.linuxObjs = host
}

// EnableWireguard registers the production WireGuard
// host. The host owns the durable catalog + the
// kernel adapter; the loopback IPC dispatches every
// mutation through the authorisation gate before the
// underlying wireguard.API runs.
func (h *Handler) EnableWireguard(host *WireguardHost) {
	h.wireguard = host
}

// EnableXray registers the production Xray host. The
// host owns the durable catalog + the runtime; the
// loopback IPC dispatches every mutation through the
// authorisation gate before the underlying xray.API
// runs. On every successful mutation the API re-renders
// the config and applies it through the runtime so the
// daemon tracks the catalog state.
func (h *Handler) EnableXray(host *XrayHost) {
	h.xray = host
}

// EnableVault registers the production vault host. The host
// owns the protected secret lifecycle (Put / List / Revoke);
// the loopback IPC dispatches every request through the
// authorisation gate (ManageSecrets) before the underlying
// vault.API runs. Secret bytes never leave the agent.
func (h *Handler) EnableVault(host *VaultHost) {
	h.vault = host
}

// EnableSpeedLab registers the production Speed Lab host.
// The host owns the Manager + the bounded Linux collector;
// the loopback IPC dispatches every request through the
// authorization gate (ManageSecrets for Start / Cancel;
// Observe for List / Status) before the underlying
// speedlab.Manager runs.
func (h *Handler) EnableSpeedLab(host *SpeedLabHost) {
	h.speedlab = host
}

// EnableUPnP registers the production UPnP / NAT-PMP / PCP
// host. The host owns the runtime; the loopback IPC
// dispatches every request through the authorization gate
// (ManageServices for enable/disable/revoke, Observe for
// state). The runtime stays OFF by default.
func (h *Handler) EnableUPnP(host *UPnPHost) {
	h.upnp = host
}

// EnableWake registers the production Wake-on-LAN host.
// The host owns the bounded manager; the loopback IPC
// dispatches every request through the authorization gate
// (ManageServices) so a stale session cannot spam magic
// packets.
func (h *Handler) EnableWake(host *WakeHost) {
	h.wake = host
}

// EnableDHCP registers the read-only DHCP lease observation
// host. The host never mutates lease state; it reports what
// the DHCP server persists.
func (h *Handler) EnableDHCP(host *DhcpHost) {
	h.dhcp = host
}

// EnableFirewall registers the read-only firewall snapshot
// host. It never mutates rule state.
func (h *Handler) EnableFirewall(host *FirewallHost) {
	h.firewall = host
}

// EnableFirewallRules registers the typed firewall rule
// management host (beta.4). Mutations apply atomically with
// verify + rollback inside the host.
func (h *Handler) EnableFirewallRules(host *FirewallRulesService) {
	h.fwrulesH = host
}

// EnableWAN registers the beta.4 WAN staging/observation
// host. Live apply is refused until the managed-routing
// integration exists.
func (h *Handler) EnableWAN(host *WanHost) {
	h.wan = host
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if strings.HasPrefix(r.URL.Path, NetworkPrefix) {
		h.serveNetwork(w, r)
		return
	}
	if r.URL.EscapedPath() == DoctorPath {
		h.ServeDoctor(w, r)
		return
	}
	if r.URL.EscapedPath() == SDWANPath {
		if h.sdwan == nil {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			problem(w, 503, "sdwan_unavailable")
			return
		}
		h.sdwan.ServeSDWAN(w, r)
		return
	}
	if r.URL.EscapedPath() == LinkFactsPath {
		h.ServeLinkFacts(w, r)
		return
	}
	if r.URL.EscapedPath() == LinkToolsPath {
		h.ServeLinkTools(w, r)
		return
	}
	if r.URL.EscapedPath() == ConntrackPath {
		h.ServeConntrack(w, r)
		return
	}
	if r.URL.EscapedPath() == ExplainPath {
		if h.explain == nil {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			problem(w, 503, "explain_unavailable")
			return
		}
		h.explain.ServeExplain(w, r)
		return
	}
	if r.URL.EscapedPath() == AcmePath || strings.HasPrefix(r.URL.EscapedPath(), AcmePath+"/") {
		if h.acme == nil {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			problem(w, 503, "acme_unavailable")
			return
		}
		h.acme.ServeAcme(w, r)
		return
	}
	if r.URL.EscapedPath() == Ipv6pdPath || strings.HasPrefix(r.URL.EscapedPath(), Ipv6pdPath+"/") {
		if h.ipv6pd == nil {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			problem(w, 503, "ipv6pd_unavailable")
			return
		}
		h.ipv6pd.ServeIpv6pd(w, r)
		return
	}
	if strings.HasPrefix(r.URL.EscapedPath(), DhcpSnoopPath) {
		if h.dhcpsnoop == nil {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			problem(w, 503, "dhcpsnoop_unavailable")
			return
		}
		h.dhcpsnoop.ServeDhcpSnoop(w, r)
		return
	}
	if r.URL.EscapedPath() == PortSecurityPath || strings.HasPrefix(r.URL.EscapedPath(), PortSecurityPath+"/") {
		if h.portsec == nil {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			problem(w, 503, "portsec_unavailable")
			return
		}
		h.portsec.ServePortSecurity(w, r)
		return
	}
	if r.URL.EscapedPath() == AcceptancePath || r.URL.EscapedPath() == AcceptancePath+"/run" {
		h.ServeAcceptance(w, r)
		return
	}
	if r.URL.EscapedPath() == ExternalTunnelsPath {
		h.ServeExternalTunnels(w, r)
		return
	}
	if r.URL.EscapedPath() == NAT66Path {
		h.ServeNAT66(w, r)
		return
	}
	if r.URL.EscapedPath() == IntCAPath || strings.HasPrefix(r.URL.EscapedPath(), IntCAPath+"/") {
		if h.intca == nil {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			problem(w, 503, "intca_unavailable")
			return
		}
		h.intca.ServeIntCA(w, r)
		return
	}
	if r.URL.EscapedPath() == RadiusPath {
		if h.radius == nil {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			problem(w, 503, "radius_unavailable")
			return
		}
		h.radius.ServeRadius(w, r)
		return
	}
	if r.URL.EscapedPath() == WebhooksPath || strings.HasPrefix(r.URL.EscapedPath(), WebhooksPath+"/") {
		if h.webhooks == nil {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			problem(w, 503, "webhooks_unavailable")
			return
		}
		h.webhooks.ServeWebhooks(w, r)
		return
	}
	if r.URL.EscapedPath() == NetToolsRunPath {
		if h.nettools == nil {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			problem(w, 503, "nettools_unavailable")
			return
		}
		h.nettools.ServeNetToolsRun(w, r)
		return
	}
	if r.URL.EscapedPath() == DiagJobsRunPath {
		if h.diagRun == nil {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			problem(w, 503, "diagrun_unavailable")
			return
		}
		h.diagRun.ServeDiagJobsRun(w, r)
		return
	}
	if r.URL.EscapedPath() == TimePath || r.URL.EscapedPath() == TimePath+"/config" {
		if h.timeHost == nil {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			problem(w, 503, "time_unavailable")
			return
		}
		h.timeHost.ServeTime(w, r)
		return
	}
	if strings.HasPrefix(r.URL.EscapedPath(), DDNSPath) {
		if h.ddns == nil {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			problem(w, 503, "ddns_unavailable")
			return
		}
		h.ddns.ServeDDNS(w, r)
		return
	}
	if r.URL.EscapedPath() == TopologyPath {
		h.ServeTopology(w, r)
		return
	}
	if r.URL.EscapedPath() == MultiWANPath {
		h.ServeMultiWAN(w, r)
		return
	}
	if r.URL.EscapedPath() == QoSPath {
		h.ServeQoS(w, r)
		return
	}
	if r.URL.EscapedPath() == QoSApplyPath {
		h.ServeQoSApply(w, r)
		return
	}
	if r.URL.EscapedPath() == QoSRollbackPath {
		h.ServeQoSRollback(w, r)
		return
	}
	if r.URL.EscapedPath() == QoSConfirmPath {
		h.ServeQoSConfirm(w, r)
		return
	}
	if r.URL.EscapedPath() == UPSPath {
		h.ServeUPS(w, r)
		return
	}
	if r.URL.EscapedPath() == UPSProbePath {
		h.ServeUPSProbe(w, r)
		return
	}
	if r.URL.EscapedPath() == MigratePath {
		h.ServeMigrate(w, r)
		return
	}
	if r.URL.EscapedPath() == SitesPath {
		h.ServeSites(w, r)
		return
	}
	if r.URL.EscapedPath() == WifiPath {
		h.ServeWifi(w, r)
		return
	}
	if r.URL.EscapedPath() == WifiTopologyPath {
		h.ServeWifiTopology(w, r)
		return
	}
	if r.URL.EscapedPath() == WifiApplyPath {
		h.ServeWifiApply(w, r)
		return
	}
	if r.URL.EscapedPath() == WifiConfirmPath {
		h.ServeWifiConfirm(w, r, true)
		return
	}
	if r.URL.EscapedPath() == WifiRollbackPath {
		h.ServeWifiConfirm(w, r, false)
		return
	}
	if r.URL.EscapedPath() == ReadinessPath {
		h.serveReadiness(w, r)
		return
	}
	if r.URL.EscapedPath() == ProvenancePath {
		h.serveProvenance(w, r)
		return
	}
	if r.URL.EscapedPath() == FirstRunPath {
		h.serveFirstRun(w, r)
		return
	}
	if r.URL.EscapedPath() == DiagJobPath {
		h.serveDiagJobs(w, r)
		return
	}
	if r.URL.EscapedPath() == UpgradePath {
		h.serveUpgrade(w, r)
		return
	}
	if r.URL.EscapedPath() == UpgradeStagePath {
		h.serveUpgradeStage(w, r)
		return
	}
	if r.URL.EscapedPath() == UpgradeActivatePath {
		h.serveUpgradeActivate(w, r)
		return
	}
	if r.URL.EscapedPath() == UpgradeRollbackPath {
		h.serveUpgradeRollback(w, r)
		return
	}
	if r.URL.EscapedPath() == BackupPath {
		h.serveBackup(w, r)
		return
	}
	// The backup export host handles the signed-envelope export
	// surface (POST creates an envelope; GET lists or downloads).
	// Without this dispatch the export POST reached the fallback 404
	// and the backup export was unreachable through the IPC (two-VM
	// witness: 'unknown_operation' from the agent).
	if strings.HasPrefix(r.URL.EscapedPath(), BackupExportPath) && h.backupExport != nil {
		h.backupExport.ServeBackupExport(w, r)
		return
	}
	if (r.URL.EscapedPath() == BackupImportPath || r.URL.EscapedPath() == BackupRestore2Path) && h.envelopeRestore != nil {
		h.envelopeRestore.ServeHTTP(w, r)
		return
	}
	if r.URL.EscapedPath() == BackupRestorePath || r.URL.EscapedPath() == BackupRestorePath+"/reconcile" {
		h.serveBackupRestore(w, r)
		return
	}
	if r.URL.EscapedPath() == AnycastPath {
		if h.anycast == nil {
			NewAnycastHost(nil).ServeAnycast(w, r)
			return
		}
		h.anycast.ServeAnycast(w, r)
		return
	}
	if r.URL.EscapedPath() == ZTPPath || r.URL.EscapedPath() == ZTPIssuePath {
		if h.ztp == nil {
			NewZTPHost(nil).ServeZTP(w, r)
			return
		}
		h.ztp.ServeZTP(w, r)
		return
	}
	if strings.HasPrefix(r.URL.EscapedPath(), LinuxObjectsPathPrefix) {
		if h.linuxObjs == nil {
			NewLinuxObjectsHost(nil).ServeHTTP(w, r)
			return
		}
		h.linuxObjs.ServeHTTP(w, r)
		return
	}
	if strings.HasPrefix(r.URL.EscapedPath(), WireguardPath) {
		if h.wireguard == nil {
			NewWireguardHost(nil, nil).ServeHTTP(w, r)
			return
		}
		h.wireguard.ServeHTTP(w, r)
		return
	}
	if strings.HasPrefix(r.URL.EscapedPath(), "/agent/v1/frr") {
		if h.frr == nil {
			writeFRRProblem(w, 503, "frr_unavailable", "FRR runtime is not configured.")
			return
		}
		h.frr.ServeFRR(w, r)
		return
	}
	if strings.HasPrefix(r.URL.EscapedPath(), XrayPath) {
		if h.xray == nil {
			NewXrayHost(nil, nil, nil).ServeHTTP(w, r)
			return
		}
		h.xray.ServeHTTP(w, r)
		return
	}
	if strings.HasPrefix(r.URL.EscapedPath(), VaultPath) {
		if h.vault == nil {
			NewVaultHost(nil, nil).ServeHTTP(w, r)
			return
		}
		h.vault.ServeHTTP(w, r)
		return
	}
	if strings.HasPrefix(r.URL.EscapedPath(), SpeedLabPath) {
		if h.speedlab == nil {
			NewSpeedLabHost(nil, nil).ServeHTTP(w, r)
			return
		}
		h.speedlab.ServeHTTP(w, r)
		return
	}
	if strings.HasPrefix(r.URL.EscapedPath(), UPnPPath) {
		if h.upnp == nil {
			NewUPnPHostNoRegistry(nil, nil).ServeHTTP(w, r)
			return
		}
		h.upnp.ServeHTTP(w, r)
		return
	}
	if strings.HasPrefix(r.URL.EscapedPath(), WakePath) {
		if h.wake == nil {
			NewWakeHost(nil, nil).ServeHTTP(w, r)
			return
		}
		h.wake.ServeHTTP(w, r)
		return
	}
	if strings.HasPrefix(r.URL.EscapedPath(), WanPath) {
		if h.wan == nil {
			fwrProblem(w, 503, "unavailable", "WAN management is not wired on this agent.")
			return
		}
		h.wan.ServeHTTP(w, r)
		return
	}
	if strings.HasPrefix(r.URL.EscapedPath(), FirewallRulesPath) {
		if h.fwrulesH == nil {
			fwrProblem(w, 503, "unavailable", "Firewall rule management is not wired on this agent.")
			return
		}
		h.fwrulesH.ServeHTTP(w, r)
		return
	}
	if strings.HasPrefix(r.URL.EscapedPath(), FirewallPath) {
		if h.firewall == nil {
			NewFirewallHost(func() (network.NFTSnapshot, error) {
				return network.NFTSnapshot{}, errors.New("firewall: observation source is not wired")
			}, nil).ServeHTTP(w, r)
			return
		}
		h.firewall.ServeHTTP(w, r)
		return
	}
	if strings.HasPrefix(r.URL.EscapedPath(), WatchdogPath) {
		if h.watchdogH == nil {
			problem(w, 503, "watchdog_unavailable")
			return
		}
		h.watchdogH.ServeHTTP(w, r)
		return
	}
	if strings.HasPrefix(r.URL.EscapedPath(), HotelPath) {
		if h.hotel == nil {
			problem(w, 503, "hotel_unavailable")
			return
		}
		h.hotel.ServeHTTP(w, r)
		return
	}
	if r.URL.EscapedPath() == CellularPath || strings.HasPrefix(r.URL.EscapedPath(), CellularPath+"/") {
		h.ServeCellular(w, r)
		return
	}
	if strings.HasPrefix(r.URL.EscapedPath(), ModemPath) {
		h.ServeModems(w, r)
		return
	}
	if r.URL.EscapedPath() == PortalConfigurePath && h.portalApply != nil {
		h.ServePortalConfigure(w, r)
		return
	}
	if (r.URL.EscapedPath() == PortalPath+"/confirm" || r.URL.EscapedPath() == PortalPath+"/rollback") && h.portalApply != nil {
		h.ServePortalTx(w, r, r.URL.EscapedPath() == PortalPath+"/confirm")
		return
	}
	if strings.HasPrefix(r.URL.EscapedPath(), VxlanPath) {
		if h.vxlan == nil {
			problem(w, 503, "vxlan_unavailable")
			return
		}
		h.vxlan.ServeVxlan(w, r)
		return
	}
	if strings.HasPrefix(r.URL.EscapedPath(), PortalPath) {
		if h.portal == nil {
			problem(w, 503, "portal_unavailable")
			return
		}
		h.portal.ServeHTTP(w, r)
		return
	}
	if strings.HasPrefix(r.URL.EscapedPath(), HistoryPath) {
		if h.historyH == nil {
			problem(w, 503, "history_unavailable")
			return
		}
		h.historyH.ServeHTTP(w, r)
		return
	}
	if strings.HasPrefix(r.URL.EscapedPath(), CapabilityPath) {
		h.serveCapability(w, r)
		return
	}
	if strings.HasPrefix(r.URL.EscapedPath(), DhcpPath) {
		if h.dhcp == nil {
			NewDhcpHost(func() ([]dhcpsnoop.Lease, error) {
				return nil, errors.New("dhcp: lease source is not wired")
			}, nil, "unwired").ServeHTTP(w, r)
			return
		}
		h.dhcp.ServeHTTP(w, r)
		return
	}
	if r.URL.EscapedPath() != OverviewPath {
		problem(w, 404, "unknown_operation")
		return
	}
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		problem(w, 405, "method_not_allowed")
		return
	}
	if r.URL.RawQuery != "" || r.URL.ForceQuery || r.ContentLength != 0 || len(r.TransferEncoding) != 0 {
		problem(w, 400, "invalid_request")
		return
	}
	select {
	case h.slots <- struct{}{}:
		defer func() { <-h.slots }()
	default:
		problem(w, 503, "agent_busy")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	result, err := h.observer.Overview(ctx)
	if err != nil {
		problem(w, 503, "observation_unavailable")
		return
	}
	data, err := json.Marshal(result)
	if err != nil || len(data) > model.MaxResponseBytes {
		problem(w, 503, "observation_limit")
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}
func problem(w http.ResponseWriter, status int, code string) {
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": code, "message": "Agent observation request could not be completed."}})
}

// serveReadiness renders the readiness snapshot over IPC.
// The endpoint is gated by the readiness observer: when no
// host is registered the endpoint returns 503 with a
// structured error so the UI can render a "readiness not
// configured" badge honestly.
func (h *Handler) serveReadiness(w http.ResponseWriter, r *http.Request) {
	if h.readiness == nil {
		problem(w, 503, "readiness_unavailable")
		return
	}
	if readinessHost, ok := h.readiness.(*ReadinessHost); ok {
		readinessHost.ServeReadiness(w, r)
		return
	}
	// Fallback: the observer satisfies our snapshot shape.
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		problem(w, 405, "method_not_allowed")
		return
	}
	if r.URL.RawQuery != "" || r.URL.ForceQuery || r.ContentLength != 0 || len(r.TransferEncoding) != 0 {
		problem(w, 400, "invalid_request")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 1500*time.Millisecond)
	defer cancel()
	rows, err := h.readiness.Snapshot(ctx)
	if err != nil {
		problem(w, 503, "readiness_unavailable")
		return
	}
	data, err := json.Marshal(map[string]any{"version": 1, "updatedAt": time.Now().UTC(), "features": rows})
	if err != nil {
		problem(w, 503, "readiness_limit")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// serveBackup renders the G17 backup catalog / restore
// plan over IPC.
func (h *Handler) serveBackup(w http.ResponseWriter, r *http.Request) {
	if h.backup == nil {
		NewBackupHost(nil).ServeBackup(w, r)
		return
	}
	if host, ok := h.backup.(*BackupHost); ok {
		host.ServeBackup(w, r)
		return
	}
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		problem(w, 405, "method_not_allowed")
		return
	}
	if r.URL.ForceQuery || r.ContentLength != 0 || len(r.TransferEncoding) != 0 {
		problem(w, 400, "invalid_request")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 1500*time.Millisecond)
	defer cancel()
	id := r.URL.Query().Get("id")
	if id == "" {
		backups, err := h.backup.List(ctx)
		if err != nil {
			problem(w, 503, "backup_unavailable")
			return
		}
		resp := map[string]any{"version": 1, "updatedAt": time.Now().UTC(), "backups": backups}
		data, _ := json.Marshal(resp)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
		return
	}
	plan, err := h.backup.Plan(ctx, id)
	if err != nil {
		problem(w, 503, "backup_plan_unavailable")
		return
	}
	resp := map[string]any{"version": 1, "updatedAt": time.Now().UTC(), "plan": plan}
	data, _ := json.Marshal(resp)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// serveBackupRestore runs the production restore
// lifecycle (DV08 production-path). A nil host
// returns 503; the agent composition root refuses to
// register a host without a real Executor + JournalStore.
func (h *Handler) serveBackupRestore(w http.ResponseWriter, r *http.Request) {
	if h.restore == nil {
		writeRestoreProblem(w, 503, "backup_restore_unavailable", "Backup restore is not enabled.")
		return
	}
	h.restore.ServeRestore(w, r)
}

// upgradeOrchestrator returns the OrchestratorAdapter
// behind h.upgrade if one is wired. Used by the stage /
// activate / rollback IPC routes. A nil observer (or an
// observer that is NOT an OrchestratorAdapter — e.g. a
// stub UpgradeHost) yields 503 upgrade_unavailable.
type upgradeMutator interface {
	Stage(context.Context, http.ResponseWriter, *http.Request)
	Activate(context.Context, http.ResponseWriter, *http.Request)
	Rollback(context.Context, http.ResponseWriter, *http.Request)
}

func (h *Handler) upgradeOrchestrator() upgradeMutator {
	if h.upgrade == nil {
		return nil
	}
	if oa, ok := h.upgrade.(upgradeMutator); ok {
		return oa
	}
	return nil
}

// serveUpgradeStage accepts a base64-encoded signed .duck
// package and runs the production orchestrator's Stage
// (preflight + materialize + Candidate).
func (h *Handler) serveUpgradeStage(w http.ResponseWriter, r *http.Request) {
	if !h.authorizeUpgrade(w, r) {
		return
	}
	oa := h.upgradeOrchestrator()
	if oa == nil {
		writeUpgradeProblem(w, 503, "upgrade_unavailable", "Upgrade orchestrator is not configured.")
		return
	}
	// Admission has passed. A full signed package can outlive
	// lifecycle.Serve's short default response budget, exactly as at the
	// public API. Extend only this stage operation: 30s to receive the
	// payload, then a bounded 35s response budget — still strictly bounded,
	// and every other Agent route keeps its existing deadline.
	controller := http.NewResponseController(w)
	if err := controller.SetReadDeadline(time.Now().Add(30 * time.Second)); err != nil && !errors.Is(err, http.ErrNotSupported) {
		writeUpgradeProblem(w, 503, "upgrade_unavailable", "Stage receive deadline unavailable.")
		return
	}
	if err := controller.SetWriteDeadline(time.Now().Add(35 * time.Second)); err != nil && !errors.Is(err, http.ErrNotSupported) {
		writeUpgradeProblem(w, 503, "upgrade_unavailable", "Stage response deadline unavailable.")
		return
	}
	oa.Stage(r.Context(), w, r)
}

// serveUpgradeActivate promotes Candidate -> Active.
func (h *Handler) serveUpgradeActivate(w http.ResponseWriter, r *http.Request) {
	if !h.authorizeUpgrade(w, r) {
		return
	}
	oa := h.upgradeOrchestrator()
	if oa == nil {
		writeUpgradeProblem(w, 503, "upgrade_unavailable", "Upgrade orchestrator is not configured.")
		return
	}
	oa.Activate(r.Context(), w, r)
}

// serveUpgradeRollback promotes Previous -> Active.
func (h *Handler) serveUpgradeRollback(w http.ResponseWriter, r *http.Request) {
	if !h.authorizeUpgrade(w, r) {
		return
	}
	oa := h.upgradeOrchestrator()
	if oa == nil {
		writeUpgradeProblem(w, 503, "upgrade_unavailable", "Upgrade orchestrator is not configured.")
		return
	}
	oa.Rollback(r.Context(), w, r)
}

// serveUpgrade renders the G16 upgrade status over IPC.
func (h *Handler) serveUpgrade(w http.ResponseWriter, r *http.Request) {
	if h.upgrade == nil {
		// Fall back to the stub host so the endpoint is
		// always observable.
		NewUpgradeHost(nil).ServeUpgrade(w, r)
		return
	}
	if host, ok := h.upgrade.(*UpgradeHost); ok {
		host.ServeUpgrade(w, r)
		return
	}
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		problem(w, 405, "method_not_allowed")
		return
	}
	if r.URL.ForceQuery || r.ContentLength != 0 || len(r.TransferEncoding) != 0 || r.URL.RawQuery != "" {
		problem(w, 400, "invalid_request")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 1500*time.Millisecond)
	defer cancel()
	status, err := h.upgrade.Status(ctx)
	resp := UpgradeStatus{Version: 1, UpdatedAt: time.Now().UTC(), Healthy: false}
	if err == nil {
		resp = status
		if resp.Version == 0 {
			resp.Version = 1
		}
		if resp.UpdatedAt.IsZero() {
			resp.UpdatedAt = time.Now().UTC()
		}
	} else {
		resp.Notes = []string{"upgrade status unavailable: " + err.Error()}
	}
	data, err := json.Marshal(resp)
	if err != nil {
		problem(w, 503, "upgrade_limit")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// serveDiagJobs renders the G19 diagnostic job list over
// IPC. The endpoint is gated by the diagjobs observer;
// missing host returns 503.
func (h *Handler) serveDiagJobs(w http.ResponseWriter, r *http.Request) {
	if h.diagjobs == nil {
		problem(w, 503, "diagjobs_unavailable")
		return
	}
	if host, ok := h.diagjobs.(*DiagJobHost); ok {
		host.ServeDiagJobs(w, r)
		return
	}
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		problem(w, 405, "method_not_allowed")
		return
	}
	if r.URL.ForceQuery || r.ContentLength != 0 || len(r.TransferEncoding) != 0 {
		problem(w, 400, "invalid_request")
		return
	}
	resp := map[string]any{"version": 1, "updatedAt": time.Now().UTC()}
	if id := r.URL.Query().Get("id"); id != "" {
		if j, ok := h.diagjobs.Get(id); ok {
			resp["jobs"] = []any{j}
		}
	} else {
		resp["jobs"] = h.diagjobs.List()
	}
	data, err := json.Marshal(resp)
	if err != nil {
		problem(w, 503, "diagjobs_limit")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// serveFirstRun renders the G18 first-run status over IPC.
func (h *Handler) serveFirstRun(w http.ResponseWriter, r *http.Request) {
	if h.firstrun == nil {
		problem(w, 503, "firstrun_unavailable")
		return
	}
	if host, ok := h.firstrun.(*FirstRunHost); ok {
		host.ServeFirstRun(w, r)
		return
	}
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		problem(w, 405, "method_not_allowed")
		return
	}
	if r.URL.ForceQuery || r.ContentLength != 0 || len(r.TransferEncoding) != 0 || r.URL.RawQuery != "" {
		problem(w, 400, "invalid_request")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 1500*time.Millisecond)
	defer cancel()
	state, err := h.firstrun.Status(ctx)
	resp := map[string]any{"version": 1, "updatedAt": time.Now().UTC()}
	if err == nil {
		resp["completed"] = state.Completed()
		resp["state"] = state
	} else if errors.Is(err, firstrun.ErrNotInitialised) {
		resp["pending"] = true
	} else {
		problem(w, 503, "firstrun_unavailable")
		return
	}
	data, err := json.Marshal(resp)
	if err != nil {
		problem(w, 503, "firstrun_limit")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// serveProvenance renders the combined ownership +
// provenance view over IPC (G08). The endpoint is gated
// by the provenance observer; missing host returns 503.
func (h *Handler) serveProvenance(w http.ResponseWriter, r *http.Request) {
	if h.provenance == nil {
		problem(w, 503, "provenance_unavailable")
		return
	}
	if host, ok := h.provenance.(*ProvenanceHost); ok {
		host.ServeProvenance(w, r)
		return
	}
	// Generic fallback: the observer satisfies our shape.
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		problem(w, 405, "method_not_allowed")
		return
	}
	if r.URL.ForceQuery || r.ContentLength != 0 || len(r.TransferEncoding) != 0 {
		problem(w, 400, "invalid_request")
		return
	}
	kind := r.URL.Query().Get("kind")
	id := r.URL.Query().Get("id")
	if (kind == "") != (id == "") {
		problem(w, 400, "invalid_request")
		return
	}
	resp := map[string]any{"version": 1, "updatedAt": time.Now().UTC()}
	if kind != "" && id != "" {
		obj := lifecycle.Object{Kind: lifecycle.ObjectKind(kind), ID: id}
		if obj.Valid() {
			if rec, ok := h.provenance.Ownership(obj); ok {
				resp["ownership"] = rec
			}
			resp["history"] = h.provenance.Provenance(obj)
		}
	}
	data, err := json.Marshal(resp)
	if err != nil {
		problem(w, 503, "provenance_limit")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// EnablePortal registers the captive portal host.
func (h *Handler) EnablePortal(host *PortalHost) {
	h.portal = host
}

// EnableHotel registers the Hotel Mode host.
func (h *Handler) EnableHotel(host *HotelHost) {
	h.hotel = host
}

// EnableWatchdog registers the watchdog host.
func (h *Handler) EnableWatchdog(host *WatchdogHost) {
	h.watchdogH = host
}
