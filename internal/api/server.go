// Package api implements the authenticated, loopback management boundary.
package api

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/doctor"
	"github.com/CrazyDuckLab/DuckOS/internal/engine"
	"github.com/CrazyDuckLab/DuckOS/internal/healthauth"
	"github.com/CrazyDuckLab/DuckOS/internal/identity"
	"github.com/CrazyDuckLab/DuckOS/internal/migrate"
	"github.com/CrazyDuckLab/DuckOS/internal/model"
	"github.com/CrazyDuckLab/DuckOS/internal/multiwan"
	"github.com/CrazyDuckLab/DuckOS/internal/object"
	"github.com/CrazyDuckLab/DuckOS/internal/qos"
	"github.com/CrazyDuckLab/DuckOS/internal/sites"
	"github.com/CrazyDuckLab/DuckOS/internal/state"
	"github.com/CrazyDuckLab/DuckOS/internal/topology"
	"github.com/CrazyDuckLab/DuckOS/internal/ups"
	"github.com/CrazyDuckLab/DuckOS/internal/wifi"
	"github.com/CrazyDuckLab/DuckOS/pkg/buildinfo"
)

type Engine interface {
	Overview(context.Context) ([]byte, error)
	Ready(context.Context) error
	Readiness(context.Context) (engine.ReadinessSnapshot, error)
	Doctor(context.Context) (doctor.Snapshot, error)
	Topology(context.Context) (topology.Graph, error)
	MultiWAN(context.Context) (multiwan.Topology, map[string]multiwan.Selection, map[string]string, map[string]multiwan.ProbeQuality, error)
	MultiWANProxy(ctx context.Context, method, path, token string, body io.Reader) (status int, data []byte, contentType string, err error)
	Capabilities(ctx context.Context) ([]byte, error)
	History(ctx context.Context) ([]byte, error)
	Modems(ctx context.Context) ([]byte, error)
	SDWAN(ctx context.Context) ([]byte, error)
	LinkFacts(ctx context.Context) ([]byte, error)
	LinkTools(ctx context.Context) ([]byte, error)
	Conntrack(ctx context.Context) ([]byte, error)
	Explain(ctx context.Context, src, dst string) ([]byte, error)
	Time(ctx context.Context) ([]byte, error)
	TimeConfig(ctx context.Context, token, payload []byte) ([]byte, error)
	DiagJobs(ctx context.Context) ([]byte, error)
	DiagJobRun(ctx context.Context, token, kind, requestedBy string) ([]byte, error)
	NetToolRun(ctx context.Context, token, tool, target string) ([]byte, error)
	WebhooksProxy(ctx context.Context, method, path, token string, body io.Reader) (status int, data []byte, contentType string, err error)
	RadiusProxy(ctx context.Context, method, path, token string, body io.Reader) (status int, data []byte, contentType string, err error)
	IntCAProxy(ctx context.Context, method, path, token string, body io.Reader) (status int, data []byte, contentType string, err error)
	AcmeProxy(ctx context.Context, method, path, token string, body io.Reader) (status int, data []byte, contentType string, err error)
	// PortSecurityProxy forwards the port-security surface (P012)
	// to the Agent; the Agent enforces ConfigureNetwork on mutations.
	PortSecurityProxy(ctx context.Context, method, path, token string, body io.Reader) (status int, data []byte, contentType string, err error)
	AcmeChallengeAnswer(ctx context.Context, token string) (string, bool)
	NAT66(ctx context.Context) ([]byte, error)
	ExternalTunnels(ctx context.Context) ([]byte, error)
	Acceptance(ctx context.Context) ([]byte, error)
	// AcceptanceRun executes the in-process scenarios through the
	// Agent (ConfigureNetwork inside the Agent).
	AcceptanceRun(ctx context.Context, token string) ([]byte, error)
	Watchdog(ctx context.Context, token ...string) ([]byte, error)
	WatchdogExitSafeMode(ctx context.Context, token ...string) (int, []byte, error)
	DDNSProxy(ctx context.Context, method, path, token string, body io.Reader) (status int, data []byte, contentType string, err error)
	PortalProxy(ctx context.Context, method, path, token string, body io.Reader) (status int, data []byte, contentType string, err error)
	WifiProxy(ctx context.Context, method, path, token string, body io.Reader) (status int, data []byte, contentType string, err error)
	CellularProxy(ctx context.Context, method, path, token string, body io.Reader) (status int, data []byte, contentType string, err error)
	HotelProxy(ctx context.Context, method, path, token string, body io.Reader) (status int, data []byte, contentType string, err error)
	// VxlanProxy forwards the public /api/v1/vxlan* surface to the
	// Agent IPC (CA-008): GET status, PUT transactional apply, POST
	// confirm / rollback. The Agent re-authorizes the forwarded
	// identity.
	VxlanProxy(ctx context.Context, method, path, token string, body io.Reader) (status int, data []byte, contentType string, err error)
	QoS(context.Context, string) (qos.Status, error)
	QoSPlan(ctx context.Context, token, link string, rateKbps int, direction, algorithm string) (qos.Plan, error)
	QoSApply(context.Context, string, qos.Plan) (qos.ApplyOutcome, error)
	QoSRollback(context.Context, string) (qos.ApplyOutcome, error)
	QoSConfirm(context.Context, string) (qos.ApplyOutcome, error)
	UPS(context.Context) (ups.Status, error)
	UPSProbe(context.Context) error
	Migrate(context.Context, migrate.Source, []byte) (migrate.Plan, error)
	Sites(context.Context) (sites.Status, error)
	Wifi(context.Context) (wifi.Status, error)
	Config() *engine.Config
	ObjectList(context.Context, string, string, object.CollectionParams) (object.Collection, error)
	Upgrade(context.Context) ([]byte, error)
	// UpgradeStage proxies a public
	// /api/v1/upgrade/stage POST to the Agent
	// /agent/v1/upgrade/stage IPC. DV07
	// production-path contract. The forwarded
	// operator identity is re-authorized at the
	// Agent against ManageUpdates.
	UpgradeStage(context.Context, string, []byte) ([]byte, error)
	// UpgradeActivate proxies a public
	// /api/v1/upgrade/activate POST to the Agent.
	UpgradeActivate(context.Context, string, []byte) ([]byte, error)
	// UpgradeRollback proxies a public
	// /api/v1/upgrade/rollback POST to the Agent.
	UpgradeRollback(context.Context, string, []byte) ([]byte, error)
	// FRR proxies the public /api/v1/frr GET to the
	// Agent /agent/v1/frr IPC. DV09 production-path.
	FRR(context.Context, string) ([]byte, error)
	// FRRApply proxies a public /api/v1/frr/apply
	// POST to the Agent.
	FRRApply(context.Context, string, []byte) ([]byte, error)
	// FRRRollback proxies a public
	// /api/v1/frr/rollback POST to the Agent.
	FRRRollback(context.Context, string, []byte) ([]byte, error)
	// FRRConfirm commits the pending FRR Safe Apply transaction.
	FRRConfirm(context.Context, string, []byte) ([]byte, error)
	// DhcpSnoopProxy forwards the DHCP snooping / DAI surface.
	DhcpSnoopProxy(context.Context, string, string, string, io.Reader) (int, []byte, string, error)
	// Ipv6pdProxy forwards the IPv6 PD surface.
	Ipv6pdProxy(context.Context, string, string, string, io.Reader) (int, []byte, string, error)
	ZTPIssue(context.Context, []byte) ([]byte, error)
	ZTPRedeem(context.Context, []byte) ([]byte, error)
	Backup(context.Context, string) ([]byte, error)
	// BackupRestore proxies a public
	// /api/v1/backup/restore POST to the Agent
	// /agent/v1/backup/restore IPC. DV08
	// production-path contract.
	BackupRestore(context.Context, []byte) ([]byte, error)
	// WireGuardProxy proxies the public /api/v1/wireguard/*
	// mutation to the privileged Agent
	// /agent/v1/wireguard/wireguard/v1/* IPC. The Engine
	// is the canonical bridge: it owns the Unix socket
	// client, the size cap and the typed-error envelope.
	// DV04-WG production-path contract.
	WireGuardProxy(ctx context.Context, method, path, rawQuery, token string, body io.Reader) (status int, data []byte, contentType string, err error)
	// XrayProxy proxies the public /api/v1/xray/*
	// mutation to the privileged Agent
	// /agent/v1/xray/xray/v1/* IPC. DV04-XRAY
	// production-path contract. rawQuery is the
	// unparsed query string (e.g. ?server=ID for
	// /users, ?cursor=VAL for /subscriptions).
	// nodeCredential carries the X-Node-Credential value for the
	// canonical node-auth route only (engine.IsXrayNodeAuthPath).
	XrayProxy(ctx context.Context, method, path, rawQuery, token, nodeCredential, peerIP string, body io.Reader) (status int, data []byte, contentType string, err error)
	// VaultProxy proxies the public /api/v1/vault/*
	// request to the privileged Agent
	// /agent/v1/vault/vault/v1/* IPC. DV04-VAULT
	// production-path contract. The vault never returns
	// secret bytes.
	VaultProxy(ctx context.Context, method, path, rawQuery, token string, body io.Reader) (status int, data []byte, contentType string, err error)
	// SpeedLabProxy proxies the public /api/v1/speedlab/*
	// request to the privileged Agent
	// /agent/v1/speedlab/* IPC. The Speed Lab never opens a
	// network connection from the public API path; only the
	// Agent collector is allowed to dial. DV04-SPEEDLAB
	// production-path contract.
	SpeedLabProxy(ctx context.Context, method, path, token string, body io.Reader) (status int, data []byte, contentType string, err error)
	// UPnPProxy proxies the public /api/v1/upnp/* request
	// to the privileged Agent /agent/v1/upnp/* IPC. The
	// public API never opens a network listener; only the
	// Agent is allowed to mutate nftables state. P065
	// production-path contract.
	UPnPProxy(ctx context.Context, method, path, token string, body io.Reader) (status int, data []byte, contentType string, err error)
	// WakeProxy proxies the public /api/v1/wake/* request
	// to the privileged Agent /agent/v1/wake/* IPC. Wake
	// never opens a raw socket from the public API path;
	// only the Agent is allowed to dial UDP/9. P065
	// production-path contract.
	WakeProxy(ctx context.Context, method, path, token string, body io.Reader) (status int, data []byte, contentType string, err error)
	// DhcpProxy proxies the public /api/v1/dhcp/* read-only
	// lease observation to the Agent IPC (beta.4).
	DhcpProxy(ctx context.Context, method, path, token string, body io.Reader) (status int, data []byte, contentType string, err error)
	// FirewallProxy proxies the public /api/v1/firewall/rules
	// read-only owned-table snapshot to the Agent IPC (beta.4).
	FirewallProxy(ctx context.Context, method, path, token string, body io.Reader) (status int, data []byte, contentType string, err error)
	// WanProxy proxies the public /api/v1/wan/* staging and
	// observation surface to the Agent IPC (beta.4).
	WanProxy(ctx context.Context, method, path, token string, body io.Reader) (status int, data []byte, contentType string, err error)
	// BackupExport proxies the backup export surface: POST creates
	// a signed envelope, GET lists or downloads one.
	BackupExport(ctx context.Context, method, query string, body []byte) (status int, data []byte, contentType string, err error)
	// BackupRestoreOp proxies the envelope restore verbs (import,
	// recover) to the Agent IPC with a raw body.
	BackupRestoreOp(ctx context.Context, method, path string, body []byte) (status int, data []byte, contentType string, err error)
}
type Handler struct {
	updaterHealthKey []byte
	engine           Engine
	// subscriptionDelivery serves the public /sub/ surface with
	// its own token trust model — mounted before authentication
	// (delivery must work without a management session) but after
	// the TLS / host / origin guards.
	subscriptionDelivery http.Handler
	tokenHash            [32]byte
	assertionKey         string
	port                 string
	web                  http.Handler
	webRoot              *os.Root
	slots                chan struct{}
	identity             *identity.Service
	policy               *identity.Policy
	identitySlots        chan struct{}
	tlsOnly              bool
}

// ValidateListen requires a literal loopback address; hostname resolution cannot
// accidentally broaden the bind boundary during this read-only foundation.
func ValidateListen(address string) (string, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return "", err
	}
	ip := net.ParseIP(host)
	p, e := strconv.Atoi(port)
	if ip == nil || !ip.IsLoopback() || e != nil || p < 1 || p > 65535 {
		return "", errors.New("API requires a literal loopback address and port 1..65535")
	}
	return port, nil
}

func LoadToken(filename string) (string, error) {
	info, err := os.Lstat(filename)
	if err != nil {
		return "", errors.New("API token file cannot be read")
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0037 != 0 || info.Size() > 256 {
		return "", errors.New("API token must be a regular private file, mode 0600 or 0640")
	}
	f, err := os.Open(filename)
	if err != nil {
		return "", errors.New("API token file cannot be read")
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return "", errors.New("API token file changed during open")
	}
	data, err := io.ReadAll(io.LimitReader(f, 257))
	if err != nil || len(data) > 256 {
		return "", errors.New("API token file exceeds its limit")
	}
	token := strings.TrimSpace(string(data))
	if len(token) < 32 || len(token) > 128 {
		return "", errors.New("API token must contain 32..128 characters")
	}
	for _, c := range token {
		if c < '!' || c > '~' {
			return "", errors.New("API token must contain printable non-space ASCII")
		}
	}
	return token, nil
}

// SetSubscriptionDelivery mounts the public subscription delivery
// handler. It must be called before the server starts serving.
func (h *Handler) SetSubscriptionDelivery(d http.Handler) {
	h.subscriptionDelivery = d
}

func New(engine Engine, token, listen, webDir string) (*Handler, error) {
	port, err := ValidateListen(listen)
	if err != nil {
		return nil, err
	}
	if len(token) < 32 || len(token) > 128 {
		return nil, errors.New("invalid API token length")
	}
	root, err := os.OpenRoot(webDir)
	if err != nil {
		return nil, errors.New("compiled web directory is unavailable")
	}
	index, err := root.Open("index.html")
	if err != nil {
		_ = root.Close()
		return nil, errors.New("compiled web index is unavailable")
	}
	_ = index.Close()
	return &Handler{engine: engine, tokenHash: sha256.Sum256([]byte(token)), port: port, web: http.FileServerFS(root.FS()), webRoot: root, slots: make(chan struct{}, 8)}, nil
}

func (h *Handler) EnableAgentAssertionKey(secret string) {
	h.assertionKey = secret
}
func (h *Handler) Close() error { return h.webRoot.Close() }

func (h *Handler) trustedHost(host string) bool {
	name, port, err := net.SplitHostPort(host)
	if err != nil {
		return false
	}
	if port != h.port {
		return false
	}
	return name == "localhost" || name == "127.0.0.1" || name == "::1"
}
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; font-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'; object-src 'none'")
	w.Header().Set("Cache-Control", "no-store")
	if h.tlsOnly && r.TLS == nil {
		problem(w, r, 400, errorCategoryFromCode("tls_required"), "tls_required", "TLS is required for this listener.")
		return
	}
	if !h.trustedHost(r.Host) {
		problem(w, r, 403, errorCategoryFromCode("untrusted_host"), "untrusted_host", "Management host is not allowed.")
		return
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		scheme := "http"
		if h.tlsOnly {
			scheme = "https"
		}
		u, err := url.Parse(origin)
		if err != nil || u.Scheme != scheme || u.User != nil || u.Host != r.Host || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
			problem(w, r, 403, errorCategoryFromCode("untrusted_origin"), "untrusted_origin", "Cross-origin management requests are not allowed.")
			return
		}
	}
	if site := r.Header.Get("Sec-Fetch-Site"); site == "cross-site" {
		problem(w, r, 403, errorCategoryFromCode("untrusted_origin"), "untrusted_origin", "Cross-site requests are not allowed.")
		return
	}
	if h.subscriptionDelivery != nil && (strings.HasPrefix(r.URL.Path, "/sub/") || r.URL.Path == "/sub") {
		h.subscriptionDelivery.ServeHTTP(w, r)
		return
	}
	if h.identity != nil && strings.HasPrefix(r.URL.Path, "/api/v1/auth/") {
		h.serveIdentity(w, r)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/v1/network/") {
		h.serveNetwork(w, r)
		return
	}
	if r.URL.Path == "/api/v1/clients/export" {
		h.serveClientExport(w, r)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/v1/objects/") || r.URL.Path == "/api/v1/objects" {
		h.handleObjects(w, r)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/v1/config/") || r.URL.Path == "/api/v1/config" {
		h.handleConfig(w, r)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/api" {
		// G03: per-path method gating is now done inside
		// serveAPI. The blanket GET/HEAD gate that used to
		// live here blocked POST handlers (qos/apply,
		// qos/rollback, ups/probe, migrate) from ever
		// reaching their inner method checks. Body / query
		// validation is also enforced per-path so write
		// endpoints can accept a body while read endpoints
		// still reject it.
		h.serveAPI(w, r)
		return
	}
	if strings.HasPrefix(r.URL.Path, acmeChallengeBase) {
		h.serveAcmeChallenge(w, r)
		return
	}
	h.serveWeb(w, r)
}
func (h *Handler) serveAPI(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/api/v1/health" {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			problem(w, r, 405, errorCategoryFromCode("method_not_allowed"), "method_not_allowed", "Health probe is read-only.")
			return
		}
		writeJSON(w, 200, map[string]string{"status": "ok", "schemaVersion": model.SchemaVersion})
		return
	}
	if r.URL.Path != "/api/v1/overview" && r.URL.Path != "/api/v1/ready" && r.URL.Path != "/api/v1/readiness" && r.URL.Path != "/api/v1/doctor" && r.URL.Path != "/api/v1/topology" && r.URL.Path != "/api/v1/multiwan" && r.URL.Path != "/api/v1/multiwan/topology" && r.URL.Path != "/api/v1/capabilities" && r.URL.Path != "/api/v1/history" && !strings.HasPrefix(r.URL.Path, "/api/v1/portal") && r.URL.Path != "/api/v1/modems" && r.URL.Path != "/api/v1/sdwan" && r.URL.Path != "/api/v1/linkfacts" && r.URL.Path != "/api/v1/linktools" && r.URL.Path != "/api/v1/conntrack" && r.URL.Path != "/api/v1/explain" && r.URL.Path != "/api/v1/watchdog" && r.URL.Path != "/api/v1/watchdog/safe-mode/exit" && !strings.HasPrefix(r.URL.Path, "/api/v1/hotel") && !strings.HasPrefix(r.URL.Path, "/api/v1/vxlan") && !strings.HasPrefix(r.URL.Path, "/api/v1/ddns") && r.URL.Path != "/api/v1/dns/zones" && r.URL.Path != "/api/v1/qos" && r.URL.Path != "/api/v1/qos/apply" && r.URL.Path != "/api/v1/qos/confirm" && r.URL.Path != "/api/v1/qos/rollback" && r.URL.Path != "/api/v1/qos/plan" && r.URL.Path != "/api/v1/ups" && r.URL.Path != "/api/v1/ups/probe" && r.URL.Path != "/api/v1/migrate" && r.URL.Path != "/api/v1/sites" && r.URL.Path != "/api/v1/wifi" && r.URL.Path != "/api/v1/wifi/topology" && r.URL.Path != "/api/v1/wifi/apply" && r.URL.Path != "/api/v1/wifi/confirm" && r.URL.Path != "/api/v1/wifi/rollback" && r.URL.Path != "/api/v1/cellular" && r.URL.Path != "/api/v1/cellular/plan" && r.URL.Path != "/api/v1/cellular/connect" && r.URL.Path != "/api/v1/cellular/disconnect" && r.URL.Path != "/api/v1/cellular/confirm" && r.URL.Path != "/api/v1/cellular/rollback" && r.URL.Path != "/api/v1/cellular/sim/pin" && r.URL.Path != "/api/v1/cellular/sim/puk" && r.URL.Path != "/api/v1/time" && r.URL.Path != "/api/v1/time/config" && r.URL.Path != "/api/v1/api-surface" && r.URL.Path != "/api/v1/diagjobs" && r.URL.Path != "/api/v1/diagjobs/run" && r.URL.Path != "/api/v1/nettools/run" && !strings.HasPrefix(r.URL.Path, "/api/v1/webhooks") && !strings.HasPrefix(r.URL.Path, "/api/v1/radius") && !strings.HasPrefix(r.URL.Path, "/api/v1/intca") && !strings.HasPrefix(r.URL.Path, "/api/v1/acme") && !strings.HasPrefix(r.URL.Path, "/api/v1/port-security") && !strings.HasPrefix(r.URL.Path, "/api/v1/dhcp-snoop") && !strings.HasPrefix(r.URL.Path, "/api/v1/ipv6pd") && r.URL.Path != "/api/v1/nat66" && r.URL.Path != "/api/v1/external-tunnels" && r.URL.Path != "/api/v1/acceptance" && r.URL.Path != "/api/v1/upgrade" && r.URL.Path != "/api/v1/upgrade/stage" && r.URL.Path != "/api/v1/upgrade/activate" && r.URL.Path != "/api/v1/upgrade/rollback" && r.URL.Path != "/api/v1/backup" && r.URL.Path != "/api/v1/backup/import" && r.URL.Path != "/api/v1/backup/recover" && r.URL.Path != "/api/v1/backup/download" && r.URL.Path != "/api/v1/backup/restore" && r.URL.Path != "/api/v1/frr" && r.URL.Path != "/api/v1/frr/apply" && r.URL.Path != "/api/v1/frr/confirm" && r.URL.Path != "/api/v1/frr/rollback" && r.URL.Path != "/api/v1/ztp/issue" && r.URL.Path != "/api/v1/ztp/redeem" && !strings.HasPrefix(r.URL.Path, "/api/v1/wireguard/") && r.URL.Path != "/api/v1/wireguard" && !strings.HasPrefix(r.URL.Path, "/api/v1/xray/") && r.URL.Path != "/api/v1/xray" && !strings.HasPrefix(r.URL.Path, "/api/v1/vault/") && r.URL.Path != "/api/v1/vault" && !strings.HasPrefix(r.URL.Path, "/api/v1/speedlab/") && r.URL.Path != "/api/v1/speedlab" && !strings.HasPrefix(r.URL.Path, "/api/v1/upnp/") && r.URL.Path != "/api/v1/upnp" && !strings.HasPrefix(r.URL.Path, "/api/v1/wake/") && r.URL.Path != "/api/v1/wake" && !strings.HasPrefix(r.URL.Path, "/api/v1/dhcp/") && !strings.HasPrefix(r.URL.Path, "/api/v1/firewall/") && !strings.HasPrefix(r.URL.Path, "/api/v1/wan/") {
		problem(w, r, 404, errorCategoryFromCode("not_found"), "not_found", "Unknown API operation.")
		return
	}
	readOnly := (strings.HasPrefix(r.URL.Path, "/api/v1/cellular") && r.Method == http.MethodGet) || strings.HasPrefix(r.URL.Path, "/api/v1/dhcp/") || (strings.HasPrefix(r.URL.Path, "/api/v1/firewall/") && r.Method == http.MethodGet) || (strings.HasPrefix(r.URL.Path, "/api/v1/wan/") && r.Method == http.MethodGet) || r.URL.Path == "/api/v1/overview" || r.URL.Path == "/api/v1/ready" || r.URL.Path == "/api/v1/readiness" || r.URL.Path == "/api/v1/doctor" || r.URL.Path == "/api/v1/topology" || r.URL.Path == "/api/v1/multiwan" || r.URL.Path == "/api/v1/capabilities" || r.URL.Path == "/api/v1/history" || r.URL.Path == "/api/v1/modems" || r.URL.Path == "/api/v1/sdwan" || r.URL.Path == "/api/v1/linkfacts" || r.URL.Path == "/api/v1/linktools" || r.URL.Path == "/api/v1/conntrack" || r.URL.Path == "/api/v1/explain" || r.URL.Path == "/api/v1/api-surface" || r.URL.Path == "/api/v1/time" || r.URL.Path == "/api/v1/diagjobs" || r.URL.Path == "/api/v1/webhooks" || r.URL.Path == "/api/v1/radius" || r.URL.Path == "/api/v1/intca" || r.URL.Path == "/api/v1/acme" || r.URL.Path == "/api/v1/port-security" || r.URL.Path == "/api/v1/dhcp-snoop" || r.URL.Path == "/api/v1/ipv6pd" || r.URL.Path == "/api/v1/nat66" || r.URL.Path == "/api/v1/external-tunnels" || r.URL.Path == "/api/v1/acceptance" || r.URL.Path == "/api/v1/ddns" || r.URL.Path == "/api/v1/dns/zones" || r.URL.Path == "/api/v1/watchdog" || r.URL.Path == "/api/v1/qos" || r.URL.Path == "/api/v1/qos/plan" || r.URL.Path == "/api/v1/ups" || r.URL.Path == "/api/v1/sites" || r.URL.Path == "/api/v1/wifi" || r.URL.Path == "/api/v1/upgrade" || (strings.HasPrefix(r.URL.Path, "/api/v1/hotel") && r.Method == http.MethodGet) || (strings.HasPrefix(r.URL.Path, "/api/v1/vxlan") && r.Method == http.MethodGet) || (strings.HasPrefix(r.URL.Path, "/api/v1/wireguard/") && r.Method == http.MethodGet) || r.URL.Path == "/api/v1/wireguard" && r.Method == http.MethodGet || (strings.HasPrefix(r.URL.Path, "/api/v1/xray/") && r.Method == http.MethodGet) || r.URL.Path == "/api/v1/xray" && r.Method == http.MethodGet
	// Per-path method enforcement (G03): the blanket
	// outer GET/HEAD gate has been removed, so each
	// endpoint enforces its own method and body contract.
	if readOnly {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			problem(w, r, 405, errorCategoryFromCode("method_not_allowed"), "method_not_allowed", "This endpoint is read-only.")
			return
		}
		if r.ContentLength != 0 || len(r.TransferEncoding) != 0 {
			problem(w, r, 400, errorCategoryFromCode("invalid_request"), "invalid_request", "Request bodies are not accepted on read-only endpoints.")
			return
		}
		if r.URL.ForceQuery || r.URL.RawPath != "" {
			problem(w, r, 400, errorCategoryFromCode("invalid_request"), "invalid_request", "API path is not canonical.")
			return
		}
		// G06: bounded collection parameters (limit, after)
		// are whitelisted on read-only endpoints. Unknown
		// query keys are ignored so callers cannot smuggle
		// additional parameters.
		_ = ParseCollectionParams(r.URL.RawQuery)
	}
	// B4-03 production node-auth admission: the two node-side
	// rotation endpoints authenticate with the NODE credential at
	// the Center boundary. They are admitted through the public API
	// without an operator bearer, grant NO operator privilege, and
	// only the strictly canonical POST paths pass (everything else
	// keeps the normal gate).
	nodeAuth := engine.IsXrayNodeAuthPath(r.URL.Path)
	if nodeAuth {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			problem(w, r, 405, errorCategoryFromCode("method_not_allowed"), "method_not_allowed", "Node auth is POST-only.")
			return
		}
		if r.URL.RawPath != "" {
			problem(w, r, 404, errorCategoryFromCode("not_found"), "not_found", "Unknown API operation.")
			return
		}
	}
	value := r.Header.Get("Authorization")
	token, ok := strings.CutPrefix(value, "Bearer ")
	hash := sha256.Sum256([]byte(token))
	authorized := ok && len(r.Header.Values("Authorization")) == 1 && subtle.ConstantTimeCompare(hash[:], h.tokenHash[:]) == 1
	user := identity.User{Username: "bootstrap", Role: identity.ReadOnly}
	machineHealth := healthauth.Verify(h.updaterHealthKey, r, time.Now())
	if h.identity != nil && h.identity.Enrolled() && !machineHealth {
		required := identity.Observe
		if !readOnly {
			required = identity.ConfigureNetwork
		}
		// CA-004: upgrade mutations are OTA operations, not network
		// configuration — they require ManageUpdates, not
		// network.write. The GET /api/v1/upgrade status stays
		// read-only (Observe).
		if r.URL.Path == "/api/v1/upgrade/stage" || r.URL.Path == "/api/v1/upgrade/activate" || r.URL.Path == "/api/v1/upgrade/rollback" {
			required = identity.ManageUpdates
		}
		// CA-013: the hotel guest-operation surface is gated
		// downstream by Observe (reads) and ManageGuests (mutations)
		// at the Agent boundary — the coarse external gate must
		// mirror that contract instead of demanding network.write,
		// so Reception reaches exactly the guest operations its role
		// allows and gains no network/system authority.
		if strings.HasPrefix(r.URL.Path, "/api/v1/hotel") && r.Method != http.MethodGet && r.Method != http.MethodHead {
			required = identity.ManageGuests
		}
		if r.URL.Path == "/api/v1/backup/restore" || r.URL.Path == "/api/v1/backup/download" || r.URL.Path == "/api/v1/backup/import" || r.URL.Path == "/api/v1/backup/recover" || (r.URL.Path == "/api/v1/backup" && r.Method != http.MethodGet && r.Method != http.MethodHead) {
			required = identity.ManageBackups
		}
		u, err := h.identity.Authorize(token, required)
		authorized = ok && len(r.Header.Values("Authorization")) == 1 && err == nil
		if err == nil {
			user = u
		}
	}
	if r.URL.Path == "/api/v1/backup/restore" && (h.identity == nil || !h.identity.Enrolled()) {
		authorized = false
	}
	if nodeAuth {
		// Node-only admission: no operator bearer is required and
		// none is honored — the caller keeps no user identity and
		// the node credential is verified exclusively by the Center
		// against the exact node id.
		authorized = true
		user = identity.User{}
	}
	if !authorized {
		if machineHealth {
			authorized = true
		}
	}
	if !authorized {
		w.Header().Set("WWW-Authenticate", "Bearer realm=\"DuckOS\"")
		problem(w, r, 401, errorCategoryFromCode("unauthorized"), "unauthorized", "Enter the installation access token.")
		return
	}
	select {
	case h.slots <- struct{}{}:
		defer func() { <-h.slots }()
	default:
		problem(w, r, 503, errorCategoryFromCode("api_busy"), "api_busy", "Observation capacity is busy; retry shortly.")
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/v1/wireguard/") || r.URL.Path == "/api/v1/wireguard" {
		if h.assertionKey == "" {
			problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", "Agent assertion key is not configured.")
			return
		}
		h.handleWireGuardProxy(w, r, identity.ForwardedToken(h.assertionKey, user))
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/v1/xray/") || r.URL.Path == "/api/v1/xray" {
		if h.assertionKey == "" {
			problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", "Agent assertion key is not configured.")
			return
		}
		token := identity.ForwardedToken(h.assertionKey, user)
		nodeCredential := ""
		nodePeer := ""
		if nodeAuth {
			// Dedicated least-privilege IPC principal: the forwarded
			// token only authenticates this relay call to the Agent
			// (Observe level); it carries no operator privileges. The
			// node credential travels in its own header and is
			// checked by the Center against the exact node id.
			token = identity.ForwardedToken(h.assertionKey, identity.User{Username: "duck-api-node-auth", Role: identity.ReadOnly})
			nodeCredential = r.Header.Get("X-Node-Credential")
			// F-02 trusted ingress peer: the REAL TCP source host of
			// THIS connection, observed server-side. Client-supplied
			// peer headers (X-Forwarded-For, X-Real-IP, …) are never
			// consulted; the value only feeds the Agent-side node-auth
			// rate limiter so per-peer budgets survive the Unix IPC
			// hop.
			if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil && net.ParseIP(host) != nil {
				nodePeer = host
			}
		}
		h.handleXrayProxy(w, r, token, nodeCredential, nodePeer)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/v1/vault/") || r.URL.Path == "/api/v1/vault" {
		if h.assertionKey == "" {
			problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", "Agent assertion key is not configured.")
			return
		}
		h.handleVaultProxy(w, r, identity.ForwardedToken(h.assertionKey, user))
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/v1/speedlab/") || r.URL.Path == "/api/v1/speedlab" {
		if h.assertionKey == "" {
			problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", "Agent assertion key is not configured.")
			return
		}
		h.handleSpeedLabProxy(w, r, identity.ForwardedToken(h.assertionKey, user))
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/v1/upnp/") || r.URL.Path == "/api/v1/upnp" {
		if h.assertionKey == "" {
			problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", "Agent assertion key is not configured.")
			return
		}
		h.handleUPnPProxy(w, r, identity.ForwardedToken(h.assertionKey, user))
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/v1/wake/") || r.URL.Path == "/api/v1/wake" {
		if h.assertionKey == "" {
			problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", "Agent assertion key is not configured.")
			return
		}
		h.handleWakeProxy(w, r, identity.ForwardedToken(h.assertionKey, user))
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/v1/dhcp/") {
		h.handleDhcpProxy(w, r, identity.ForwardedToken(h.assertionKey, user))
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/v1/firewall/") {
		h.handleFirewallProxy(w, r, identity.ForwardedToken(h.assertionKey, user))
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/v1/wan/") {
		h.handleWanProxy(w, r, identity.ForwardedToken(h.assertionKey, user))
		return
	}
	if r.URL.Path == "/api/v1/ready" {
		if err := h.engine.Ready(r.Context()); err != nil {
			problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", "Privileged Agent is unavailable or returned incompatible state.")
			return
		}
		writeJSON(w, 200, map[string]string{"status": "ready", "schemaVersion": model.SchemaVersion, "buildVersion": buildinfo.Version, "buildCommit": buildinfo.Commit})
		return
	}
	if r.URL.Path == "/api/v1/readiness" {
		snap, err := h.engine.Readiness(r.Context())
		if err != nil {
			problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", "Privileged Agent is unavailable or returned incompatible state.")
			return
		}
		writeJSON(w, 200, snap)
		return
	}
	if r.URL.Path == "/api/v1/doctor" {
		snap, err := h.engine.Doctor(r.Context())
		if err != nil {
			problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", "Privileged Agent is unavailable or returned incompatible state.")
			return
		}
		writeJSON(w, 200, snap)
		return
	}
	if r.URL.Path == "/api/v1/topology" {
		graph, err := h.engine.Topology(r.Context())
		if err != nil {
			problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", "Privileged Agent is unavailable or returned incompatible state.")
			return
		}
		writeJSON(w, 200, graph)
		return
	}
	if r.URL.Path == "/api/v1/watchdog/safe-mode/exit" {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			problem(w, r, 405, errorCategoryFromCode("method_not_allowed"), "method_not_allowed", "Safe-mode exit is a POST action.")
			return
		}
		if r.ContentLength != 0 || len(r.TransferEncoding) != 0 || r.URL.RawQuery != "" || r.URL.ForceQuery || r.URL.RawPath != "" {
			problem(w, r, 400, errorCategoryFromCode("invalid_request"), "invalid_request", "Safe-mode exit accepts no body or query parameters.")
			return
		}
		status, data, err := h.engine.WatchdogExitSafeMode(r.Context(), identity.ForwardedToken(h.assertionKey, user))
		if err != nil {
			problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", "Privileged Agent is unavailable.")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write(data)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/v1/acme") {
		if r.ContentLength > 8<<10 {
			problem(w, r, 413, errorCategoryFromCode("payload_too_large"), "payload_too_large", "Acme payload exceeds 8 KiB.")
			return
		}
		var body io.Reader
		if r.Body != nil {
			raw, err := io.ReadAll(io.LimitReader(r.Body, 8<<10))
			if err != nil {
				problem(w, r, 400, errorCategoryFromCode("invalid_request"), "invalid_request", "Could not read acme payload.")
				return
			}
			if len(raw) > 0 {
				body = bytes.NewReader(raw)
			}
		}
		status, data, contentType, err := h.engine.AcmeProxy(r.Context(), r.Method, r.URL.Path, identity.ForwardedToken(h.assertionKey, user), body)
		if err != nil {
			problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", err.Error())
			return
		}
		if contentType != "" {
			w.Header().Set("Content-Type", contentType)
		} else {
			w.Header().Set("Content-Type", "application/json")
		}
		w.WriteHeader(status)
		if len(data) > 0 {
			_, _ = w.Write(data)
		}
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/v1/ipv6pd") {
		var body io.Reader
		if r.Body != nil && r.ContentLength != 0 {
			raw, err := io.ReadAll(io.LimitReader(r.Body, 16<<10))
			if err != nil {
				problem(w, r, 400, errorCategoryFromCode("invalid_request"), "invalid_request", "Could not read IPv6 PD payload.")
				return
			}
			if len(raw) > 0 {
				body = bytes.NewReader(raw)
			}
		}
		status, data, contentType, err := h.engine.Ipv6pdProxy(r.Context(), r.Method, r.URL.Path, identity.ForwardedToken(h.assertionKey, user), body)
		if err != nil {
			problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", err.Error())
			return
		}
		if contentType != "" {
			w.Header().Set("Content-Type", contentType)
		} else {
			w.Header().Set("Content-Type", "application/json")
		}
		w.WriteHeader(status)
		if len(data) > 0 {
			_, _ = w.Write(data)
		}
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/v1/dhcp-snoop") {
		if r.ContentLength > 16<<10 {
			problem(w, r, 413, errorCategoryFromCode("payload_too_large"), "payload_too_large", "DHCP snooping payload exceeds 16 KiB.")
			return
		}
		var body io.Reader
		if r.Body != nil {
			raw, err := io.ReadAll(io.LimitReader(r.Body, 16<<10))
			if err != nil {
				problem(w, r, 400, errorCategoryFromCode("invalid_request"), "invalid_request", "Could not read DHCP snooping payload.")
				return
			}
			if len(raw) > 0 {
				body = bytes.NewReader(raw)
			}
		}
		status, data, contentType, err := h.engine.DhcpSnoopProxy(r.Context(), r.Method, r.URL.Path, identity.ForwardedToken(h.assertionKey, user), body)
		if err != nil {
			problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", err.Error())
			return
		}
		if contentType != "" {
			w.Header().Set("Content-Type", contentType)
		} else {
			w.Header().Set("Content-Type", "application/json")
		}
		w.WriteHeader(status)
		if len(data) > 0 {
			_, _ = w.Write(data)
		}
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/v1/port-security") {
		if r.ContentLength > 16<<10 {
			problem(w, r, 413, errorCategoryFromCode("payload_too_large"), "payload_too_large", "Port-security payload exceeds 16 KiB.")
			return
		}
		var body io.Reader
		if r.Body != nil {
			raw, err := io.ReadAll(io.LimitReader(r.Body, 16<<10))
			if err != nil {
				problem(w, r, 400, errorCategoryFromCode("invalid_request"), "invalid_request", "Could not read port-security payload.")
				return
			}
			if len(raw) > 0 {
				body = bytes.NewReader(raw)
			}
		}
		status, data, contentType, err := h.engine.PortSecurityProxy(r.Context(), r.Method, r.URL.Path, identity.ForwardedToken(h.assertionKey, user), body)
		if err != nil {
			problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", err.Error())
			return
		}
		if contentType != "" {
			w.Header().Set("Content-Type", contentType)
		} else {
			w.Header().Set("Content-Type", "application/json")
		}
		w.WriteHeader(status)
		if len(data) > 0 {
			_, _ = w.Write(data)
		}
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/v1/intca") {
		if r.ContentLength > 8<<10 {
			problem(w, r, 413, errorCategoryFromCode("payload_too_large"), "payload_too_large", "IntCA payload exceeds 8 KiB.")
			return
		}
		var body io.Reader
		if r.Body != nil {
			raw, err := io.ReadAll(io.LimitReader(r.Body, 8<<10))
			if err != nil {
				problem(w, r, 400, errorCategoryFromCode("invalid_request"), "invalid_request", "Could not read intca payload.")
				return
			}
			if len(raw) > 0 {
				body = bytes.NewReader(raw)
			}
		}
		status, data, contentType, err := h.engine.IntCAProxy(r.Context(), r.Method, r.URL.Path, identity.ForwardedToken(h.assertionKey, user), body)
		if err != nil {
			problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", err.Error())
			return
		}
		if contentType != "" {
			w.Header().Set("Content-Type", contentType)
		} else {
			w.Header().Set("Content-Type", "application/json")
		}
		w.WriteHeader(status)
		if len(data) > 0 {
			_, _ = w.Write(data)
		}
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/v1/radius") {
		if r.ContentLength > 32<<10 {
			problem(w, r, 413, errorCategoryFromCode("payload_too_large"), "payload_too_large", "Radius payload exceeds 32 KiB.")
			return
		}
		var body io.Reader
		if r.Body != nil {
			raw, err := io.ReadAll(io.LimitReader(r.Body, 32<<10))
			if err != nil {
				problem(w, r, 400, errorCategoryFromCode("invalid_request"), "invalid_request", "Could not read radius payload.")
				return
			}
			if len(raw) > 0 {
				body = bytes.NewReader(raw)
			}
		}
		status, data, contentType, err := h.engine.RadiusProxy(r.Context(), r.Method, r.URL.Path, identity.ForwardedToken(h.assertionKey, user), body)
		if err != nil {
			problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", err.Error())
			return
		}
		if contentType != "" {
			w.Header().Set("Content-Type", contentType)
		} else {
			w.Header().Set("Content-Type", "application/json")
		}
		w.WriteHeader(status)
		if len(data) > 0 {
			_, _ = w.Write(data)
		}
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/v1/webhooks") {
		if r.ContentLength > 8<<10 {
			problem(w, r, 413, errorCategoryFromCode("payload_too_large"), "payload_too_large", "Webhooks payload exceeds 8 KiB.")
			return
		}
		var body io.Reader
		if r.Body != nil {
			raw, err := io.ReadAll(io.LimitReader(r.Body, 8<<10))
			if err != nil {
				problem(w, r, 400, errorCategoryFromCode("invalid_request"), "invalid_request", "Could not read webhooks payload.")
				return
			}
			if len(raw) > 0 {
				body = bytes.NewReader(raw)
			}
		}
		status, data, contentType, err := h.engine.WebhooksProxy(r.Context(), r.Method, r.URL.Path, identity.ForwardedToken(h.assertionKey, user), body)
		if err != nil {
			problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", err.Error())
			return
		}
		if contentType != "" {
			w.Header().Set("Content-Type", contentType)
		} else {
			w.Header().Set("Content-Type", "application/json")
		}
		w.WriteHeader(status)
		if len(data) > 0 {
			_, _ = w.Write(data)
		}
		return
	}
	if r.URL.Path == "/api/v1/nettools/run" {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			problem(w, r, 405, errorCategoryFromCode("method_not_allowed"), "method_not_allowed", "Network tools accept POST only.")
			return
		}
		if r.ContentLength > 4<<10 {
			problem(w, r, 413, errorCategoryFromCode("payload_too_large"), "payload_too_large", "Network tools payload exceeds 4 KiB.")
			return
		}
		var body struct {
			Tool   string `json:"tool"`
			Target string `json:"target"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&body); err != nil || body.Tool == "" || body.Target == "" {
			problem(w, r, 400, errorCategoryFromCode("invalid_request"), "invalid_request", "Network tools body is not canonical.")
			return
		}
		data, err := h.engine.NetToolRun(r.Context(), identity.ForwardedToken(h.assertionKey, user), body.Tool, body.Target)
		if err != nil {
			problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", "Privileged Agent is unavailable.")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(200)
		_, _ = w.Write(data)
		return
	}
	if r.URL.Path == "/api/v1/diagjobs" {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", "GET")
			problem(w, r, 405, errorCategoryFromCode("method_not_allowed"), "method_not_allowed", "Diagnostics jobs listing is read-only.")
			return
		}
		data, err := h.engine.DiagJobs(r.Context())
		if err != nil {
			problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", "Privileged Agent is unavailable.")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(200)
		_, _ = w.Write(data)
		return
	}
	if r.URL.Path == "/api/v1/diagjobs/run" {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			problem(w, r, 405, errorCategoryFromCode("method_not_allowed"), "method_not_allowed", "Diagnostics run accepts POST only.")
			return
		}
		if r.ContentLength > 4<<10 {
			problem(w, r, 413, errorCategoryFromCode("payload_too_large"), "payload_too_large", "Diagnostics run exceeds 4 KiB.")
			return
		}
		var body struct {
			Kind        string `json:"kind"`
			RequestedBy string `json:"requestedBy"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&body); err != nil || body.Kind == "" {
			problem(w, r, 400, errorCategoryFromCode("invalid_request"), "invalid_request", "Diagnostics run body is not canonical.")
			return
		}
		data, err := h.engine.DiagJobRun(r.Context(), identity.ForwardedToken(h.assertionKey, user), body.Kind, "operator")
		if err != nil {
			problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", "Privileged Agent is unavailable.")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(200)
		_, _ = w.Write(data)
		return
	}
	if r.URL.Path == "/api/v1/api-surface" {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", "GET")
			problem(w, r, 405, errorCategoryFromCode("method_not_allowed"), "method_not_allowed", "The API surface manifest is read-only.")
			return
		}
		writeJSON(w, 200, map[string]any{
			"schemaVersion": model.SchemaVersion,
			"routes":        APISurface(),
		})
		return
	}
	switch r.URL.Path {
	case "/api/v1/modems", "/api/v1/watchdog", "/api/v1/sdwan", "/api/v1/linkfacts",
		"/api/v1/linktools", "/api/v1/conntrack", "/api/v1/explain", "/api/v1/nat66",
		"/api/v1/external-tunnels", "/api/v1/acceptance", "/api/v1/time":
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", "GET")
			problem(w, r, 405, "validation", "method_not_allowed", "This surface is read-only.")
			return
		}
		var data []byte
		var err error
		if r.URL.Path == "/api/v1/sdwan" {
			data, err = h.engine.SDWAN(r.Context())
		} else if r.URL.Path == "/api/v1/linkfacts" {
			data, err = h.engine.LinkFacts(r.Context())
		} else if r.URL.Path == "/api/v1/linktools" {
			data, err = h.engine.LinkTools(r.Context())
		} else if r.URL.Path == "/api/v1/conntrack" {
			data, err = h.engine.Conntrack(r.Context())
		} else if r.URL.Path == "/api/v1/explain" {
			q := r.URL.Query()
			data, err = h.engine.Explain(r.Context(), q.Get("src"), q.Get("dst"))
		} else if r.URL.Path == "/api/v1/nat66" {
			data, err = h.engine.NAT66(r.Context())
		} else if r.URL.Path == "/api/v1/external-tunnels" {
			data, err = h.engine.ExternalTunnels(r.Context())
		} else if r.URL.Path == "/api/v1/acceptance" {
			data, err = h.engine.Acceptance(r.Context())
		} else if r.URL.Path == "/api/v1/time" {
			data, err = h.engine.Time(r.Context())
		} else if r.URL.Path == "/api/v1/watchdog" {
			data, err = h.engine.Watchdog(r.Context(), identity.ForwardedToken(h.assertionKey, user))
		} else {
			data, err = h.engine.Modems(r.Context())
		}
		if err != nil {
			problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", "Privileged Agent is unavailable.")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/v1/portal") {
		h.handlePortalProxy(w, r, identity.ForwardedToken(h.assertionKey, user))
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/v1/wifi") {
		h.handleWifiProxy(w, r, identity.ForwardedToken(h.assertionKey, user))
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/v1/cellular") {
		h.handleCellularProxy(w, r, identity.ForwardedToken(h.assertionKey, user))
		return
	}
	if r.URL.Path == "/api/v1/time/config" {
		if r.Method != http.MethodPut {
			w.Header().Set("Allow", "PUT")
			problem(w, r, 405, errorCategoryFromCode("method_not_allowed"), "method_not_allowed", "Time config accepts PUT only.")
			return
		}
		if r.ContentLength > 8<<10 {
			problem(w, r, 413, errorCategoryFromCode("payload_too_large"), "payload_too_large", "Time config exceeds 8 KiB.")
			return
		}
		payload, err := io.ReadAll(io.LimitReader(r.Body, 8<<10))
		if err != nil {
			problem(w, r, 400, errorCategoryFromCode("invalid_request"), "invalid_request", "Could not read time config.")
			return
		}
		data, err := h.engine.TimeConfig(r.Context(), []byte(identity.ForwardedToken(h.assertionKey, user)), payload)
		if err != nil {
			problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", "Privileged Agent is unavailable.")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(200)
		_, _ = w.Write(data)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/v1/ddns") {
		h.handleDDNSProxy(w, r, identity.ForwardedToken(h.assertionKey, user))
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/v1/hotel") {
		h.handleHotelProxy(w, r, identity.ForwardedToken(h.assertionKey, user))
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/v1/vxlan") {
		h.handleVxlanProxy(w, r, identity.ForwardedToken(h.assertionKey, user))
		return
	}
	if r.URL.Path == "/api/v1/history" {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", "GET")
			problem(w, r, 405, "validation", "method_not_allowed", "History is read-only.")
			return
		}
		data, err := h.engine.History(r.Context())
		if err != nil {
			problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", "Privileged Agent is unavailable.")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
		return
	}
	if r.URL.Path == "/api/v1/capabilities" {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", "GET")
			problem(w, r, 405, "validation", "method_not_allowed", "Capabilities are read-only.")
			return
		}
		data, err := h.engine.Capabilities(r.Context())
		if err != nil {
			problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", "Privileged Agent is unavailable.")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
		return
	}
	if r.URL.Path == "/api/v1/multiwan/topology" {
		if r.Method != http.MethodPut {
			w.Header().Set("Allow", "PUT")
			problem(w, r, 405, "validation", "method_not_allowed", "Topology replacement requires PUT.")
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, 80<<10+1))
		if err != nil || len(body) > 80<<10 {
			problem(w, r, 400, "validation", "invalid_request", "Topology body is missing or oversized.")
			return
		}
		status, data, contentType, perr := h.engine.MultiWANProxy(r.Context(), http.MethodPut, "/agent/v1/multiwan", identity.ForwardedToken(h.assertionKey, user), bytes.NewReader(body))
		if perr != nil {
			problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", "Privileged Agent is unavailable.")
			return
		}
		w.Header().Set("Content-Type", contentType)
		w.WriteHeader(status)
		_, _ = w.Write(data)
		return
	}
	if r.URL.Path == "/api/v1/multiwan" {
		t, sel, health, quality, err := h.engine.MultiWAN(r.Context())
		if err != nil {
			problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", "Privileged Agent is unavailable or returned incompatible state.")
			return
		}
		payload := map[string]any{
			"topology":   t,
			"selections": sel,
			"health":     health,
		}
		// Recorded-probe telemetry (loss / latest RTT per member) only
		// when the host reported it — absent otherwise, never synthesized.
		if len(quality) > 0 {
			payload["probeQuality"] = quality
		}
		writeJSON(w, 200, payload)
		return
	}
	if r.URL.Path == "/api/v1/dns/zones" {
		// P054 "DNS Zones / Records" read surface: the committed
		// dns.zone records of the current configuration. Read-only;
		// edits run through the resolver editor's Safe Apply (the
		// commit path proven live). Previously 404 (REPORT finding
		// on the 22a35fe pass), leaving the page's endpoint dead.
		cfg := h.engine.Config()
		if cfg == nil {
			problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", "Config journal is not enabled on this node.")
			return
		}
		current, err := cfg.CurrentNetwork(r.Context())
		if err != nil {
			writeEngineError(w, r, err)
			return
		}
		type zoneRow struct {
			Name   string `json:"name"`
			Type   string `json:"type"`
			Value  string `json:"value"`
			Source string `json:"source"`
		}
		zones := []zoneRow{}
		for _, rec := range current.Configuration.DNS.Records {
			zones = append(zones, zoneRow{Name: rec.Name, Type: "A", Value: rec.Address, Source: "committed"})
		}
		writeJSON(w, 200, map[string]any{"schemaVersion": "1", "zones": zones})
		return
	}
	if r.URL.Path == "/api/v1/qos" {
		st, err := h.engine.QoS(r.Context(), identity.ForwardedToken(h.assertionKey, user))
		if err != nil {
			problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", "Privileged Agent is unavailable or returned incompatible state.")
			return
		}
		writeJSON(w, 200, st)
		return
	}
	if r.URL.Path == "/api/v1/qos/plan" {
		// The P067 plan generator (qos-design.md): a pure render over
		// the committed classes — the apply stays a separate explicit
		// operator action. GET-only; the preview mutates nothing.
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", "GET")
			problem(w, r, 405, errorCategoryFromCode("method_not_allowed"), "method_not_allowed", "QoS plan preview accepts GET only.")
			return
		}
		q := r.URL.Query()
		link := q.Get("link")
		rateKbps, rateErr := strconv.Atoi(q.Get("rateKbps"))
		if rateErr != nil || link == "" {
			problem(w, r, 400, errorCategoryFromCode("invalid_query"), "invalid_query", "QoS plan preview needs link and rateKbps.")
			return
		}
		plan, err := h.engine.QoSPlan(r.Context(), identity.ForwardedToken(h.assertionKey, user), link, rateKbps, q.Get("direction"), q.Get("algorithm"))
		if err != nil {
			problem(w, r, 422, errorCategoryFromCode("qos_plan_refused"), "qos_plan_refused", err.Error())
			return
		}
		writeJSON(w, 200, plan)
		return
	}
	if r.URL.Path == "/api/v1/qos/apply" {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			problem(w, r, 405, errorCategoryFromCode("method_not_allowed"), "method_not_allowed", "QoS apply requires POST.")
			return
		}
		defer func() { _ = r.Body.Close() }()
		data, err := io.ReadAll(io.LimitReader(r.Body, engine.QoSMaxBytes+1))
		if err != nil {
			problem(w, r, 400, errorCategoryFromCode("invalid_body"), "invalid_body", "QoS apply body could not be read.")
			return
		}
		if len(data) > engine.QoSMaxBytes {
			problem(w, r, 413, errorCategoryFromCode("payload_too_large"), "payload_too_large", "QoS apply body exceeds the cap.")
			return
		}
		var p qos.Plan
		dec := json.NewDecoder(strings.NewReader(string(data)))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&p); err != nil {
			problem(w, r, 400, errorCategoryFromCode("invalid_plan"), "invalid_plan", "QoS plan could not be decoded.")
			return
		}
		if err := p.Valid(); err != nil {
			problem(w, r, 400, errorCategoryFromCode("invalid_plan"), "invalid_plan", "QoS plan did not validate.")
			return
		}
		out, err := h.engine.QoSApply(r.Context(), identity.ForwardedToken(h.assertionKey, user), p)
		if err != nil {
			problem(w, r, 503, errorCategoryFromCode("qos_apply_failed"), "qos_apply_failed", err.Error())
			return
		}
		writeJSON(w, 200, out)
		return
	}
	if r.URL.Path == "/api/v1/qos/confirm" {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			problem(w, r, 405, errorCategoryFromCode("method_not_allowed"), "method_not_allowed", "QoS confirm requires POST.")
			return
		}
		out, err := h.engine.QoSConfirm(r.Context(), identity.ForwardedToken(h.assertionKey, user))
		if err != nil {
			problem(w, r, 503, errorCategoryFromCode("qos_confirm_failed"), "qos_confirm_failed", err.Error())
			return
		}
		writeJSON(w, 200, out)
		return
	}
	if r.URL.Path == "/api/v1/qos/rollback" {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			problem(w, r, 405, errorCategoryFromCode("method_not_allowed"), "method_not_allowed", "QoS rollback requires POST.")
			return
		}
		out, err := h.engine.QoSRollback(r.Context(), identity.ForwardedToken(h.assertionKey, user))
		if err != nil {
			problem(w, r, 503, errorCategoryFromCode("qos_rollback_failed"), "qos_rollback_failed", err.Error())
			return
		}
		writeJSON(w, 200, out)
		return
	}
	if r.URL.Path == "/api/v1/ups" {
		st, err := h.engine.UPS(r.Context())
		if err != nil {
			problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", "Privileged Agent is unavailable or returned incompatible state.")
			return
		}
		writeJSON(w, 200, st)
		return
	}
	if r.URL.Path == "/api/v1/ups/probe" {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			problem(w, r, 405, errorCategoryFromCode("method_not_allowed"), "method_not_allowed", "UPS probe requires POST.")
			return
		}
		if err := h.engine.UPSProbe(r.Context()); err != nil {
			problem(w, r, 503, errorCategoryFromCode("ups_probe_failed"), "ups_probe_failed", err.Error())
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.URL.Path == "/api/v1/migrate" {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			problem(w, r, 405, errorCategoryFromCode("method_not_allowed"), "method_not_allowed", "Migrate analysis requires POST.")
			return
		}
		defer func() { _ = r.Body.Close() }()
		data, err := io.ReadAll(io.LimitReader(r.Body, engine.MigrateMaxBytes+1))
		if err != nil {
			problem(w, r, 400, errorCategoryFromCode("invalid_body"), "invalid_body", "Migrate body could not be read.")
			return
		}
		if len(data) > engine.MigrateMaxBytes {
			problem(w, r, 413, errorCategoryFromCode("payload_too_large"), "payload_too_large", "Migrate body exceeds the cap.")
			return
		}
		if len(data) == 0 {
			problem(w, r, 400, errorCategoryFromCode("empty_source"), "empty_source", "Migrate body is empty.")
			return
		}
		src := migrate.Source{Filename: r.Header.Get("X-DuckOS-Migrate-Filename"), Format: migrate.FormatKind(r.Header.Get("X-DuckOS-Migrate-Format")), Provenance: r.Header.Get("X-DuckOS-Migrate-Provenance")}
		plan, err := h.engine.Migrate(r.Context(), src, data)
		if err != nil {
			problem(w, r, 422, errorCategoryFromCode("migrate_failed"), "migrate_failed", err.Error())
			return
		}
		writeJSON(w, 200, plan)
		return
	}
	if r.URL.Path == "/api/v1/sites" {
		st, err := h.engine.Sites(r.Context())
		if err != nil {
			problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", "Privileged Agent is unavailable or returned incompatible state.")
			return
		}
		writeJSON(w, 200, st)
		return
	}
	if r.URL.Path == "/api/v1/wifi" {
		st, err := h.engine.Wifi(r.Context())
		if err != nil {
			problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", "Privileged Agent is unavailable or returned incompatible state.")
			return
		}
		writeJSON(w, 200, st)
		return
	}
	if r.URL.Path == "/api/v1/upgrade" {
		data, err := h.engine.Upgrade(r.Context())
		if err != nil {
			problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", "Privileged Agent is unavailable or returned incompatible state.")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(200)
		_, _ = w.Write(data)
		return
	}
	if r.URL.Path == "/api/v1/upgrade/stage" {
		// DV07 production-path: signed update stage.
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			problem(w, r, 405, errorCategoryFromCode("method_not_allowed"), "method_not_allowed", "Stage endpoint accepts POST only.")
			return
		}
		if r.ContentLength > engine.UpgradeStageMaxBytes {
			problem(w, r, 413, errorCategoryFromCode("payload_too_large"), "payload_too_large", "Stage payload exceeds the public cap.")
			return
		}
		// Authentication and the declared size cap have already passed.
		// Extend only this upload: 30s to receive, then the Engine's
		// bounded 32s stage round trip inside a 65s response budget.
		// Other public routes retain lifecycle.Serve's short default
		// deadlines.
		controller := http.NewResponseController(w)
		if err := controller.SetReadDeadline(time.Now().Add(30 * time.Second)); err != nil && !errors.Is(err, http.ErrNotSupported) {
			problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", "Stage receive deadline unavailable.")
			return
		}
		if err := controller.SetWriteDeadline(time.Now().Add(65 * time.Second)); err != nil && !errors.Is(err, http.ErrNotSupported) {
			problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", "Stage response deadline unavailable.")
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, engine.UpgradeStageMaxBytes+1))
		if err != nil {
			problem(w, r, 400, errorCategoryFromCode("invalid_request"), "invalid_request", "Could not read stage payload.")
			return
		}
		if len(body) > engine.UpgradeStageMaxBytes {
			problem(w, r, 413, errorCategoryFromCode("payload_too_large"), "payload_too_large", "Stage payload exceeds the public cap.")
			return
		}
		data, err := h.engine.UpgradeStage(r.Context(), identity.ForwardedToken(h.assertionKey, user), body)
		var stageRefusal *engine.UpgradeRefusal
		if errors.As(err, &stageRefusal) {
			problem(w, r, stageRefusal.Status, "validation", stageRefusal.Code, stageRefusal.Message)
			return
		}
		if err != nil {
			problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", "Privileged Agent is unavailable or returned incompatible state.")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(200)
		_, _ = w.Write(data)
		return
	}
	if r.URL.Path == "/api/v1/upgrade/activate" {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			problem(w, r, 405, errorCategoryFromCode("method_not_allowed"), "method_not_allowed", "Activate endpoint accepts POST only.")
			return
		}
		body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<16))
		data, err := h.engine.UpgradeActivate(r.Context(), identity.ForwardedToken(h.assertionKey, user), body)
		var activateRefusal *engine.UpgradeRefusal
		if errors.As(err, &activateRefusal) {
			problem(w, r, activateRefusal.Status, "validation", activateRefusal.Code, activateRefusal.Message)
			return
		}
		if err != nil {
			problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", "Privileged Agent is unavailable or returned incompatible state.")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(200)
		_, _ = w.Write(data)
		return
	}
	if r.URL.Path == "/api/v1/upgrade/rollback" {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			problem(w, r, 405, errorCategoryFromCode("method_not_allowed"), "method_not_allowed", "Rollback endpoint accepts POST only.")
			return
		}
		body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<16))
		data, err := h.engine.UpgradeRollback(r.Context(), identity.ForwardedToken(h.assertionKey, user), body)
		var rollbackRefusal *engine.UpgradeRefusal
		if errors.As(err, &rollbackRefusal) {
			problem(w, r, rollbackRefusal.Status, "validation", rollbackRefusal.Code, rollbackRefusal.Message)
			return
		}
		if err != nil {
			problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", "Privileged Agent is unavailable or returned incompatible state.")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(200)
		_, _ = w.Write(data)
		return
	}
	if r.URL.Path == "/api/v1/frr" {
		// DV09 production-path: GET-only status.
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", "GET")
			problem(w, r, 405, errorCategoryFromCode("method_not_allowed"), "method_not_allowed", "FRR endpoint accepts GET only.")
			return
		}
		data, err := h.engine.FRR(r.Context(), identity.ForwardedToken(h.assertionKey, user))
		if err != nil {
			problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", "Privileged Agent is unavailable or returned incompatible state.")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(200)
		_, _ = w.Write(data)
		return
	}
	if r.URL.Path == "/api/v1/frr/apply" {
		// DV09 production-path: stage + reload.
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			problem(w, r, 405, errorCategoryFromCode("method_not_allowed"), "method_not_allowed", "FRR apply endpoint accepts POST only.")
			return
		}
		if r.ContentLength > engine.FRRApplyMaxBytes {
			problem(w, r, 413, errorCategoryFromCode("payload_too_large"), "payload_too_large", "FRR config exceeds the public cap.")
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, engine.FRRApplyMaxBytes+1))
		if err != nil {
			problem(w, r, 400, errorCategoryFromCode("invalid_request"), "invalid_request", "Could not read FRR config.")
			return
		}
		if len(body) > engine.FRRApplyMaxBytes {
			problem(w, r, 413, errorCategoryFromCode("payload_too_large"), "payload_too_large", "FRR config exceeds the public cap.")
			return
		}
		data, err := h.engine.FRRApply(r.Context(), identity.ForwardedToken(h.assertionKey, user), body)
		if err != nil {
			// The agent's refusal reason travels in the engine error
			// ("Agent rejected FRR request: HTTP <code> body=<reason>").
			// A diagnostic that hides it makes the operator's refusal
			// unexplainable (class 4.4): surface the agent body verbatim
			// — it is the agent's own problem JSON, no secrets.
			msg := err.Error()
			status := 503
			code := "agent_unavailable"
			detail := "Privileged Agent is unavailable or returned incompatible state."
			if i := strings.Index(msg, "body="); i >= 0 {
				bodyReason := msg[i+5:]
				status = 422
				code = "apply_refused"
				detail = bodyReason
			} else if strings.Contains(msg, "HTTP 409") {
				status = 409
				code = "pending-transaction"
				detail = msg
			}
			problem(w, r, status, errorCategoryFromCode(code), code, detail)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(200)
		_, _ = w.Write(data)
		return
	}
	if r.URL.Path == "/api/v1/frr/confirm" {
		// Commit the pending FRR Safe Apply transaction.
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			problem(w, r, 405, errorCategoryFromCode("method_not_allowed"), "method_not_allowed", "FRR confirm endpoint accepts POST only.")
			return
		}
		if r.ContentLength > engine.FRRApplyMaxBytes {
			problem(w, r, 413, errorCategoryFromCode("payload_too_large"), "payload_too_large", "FRR confirm payload exceeds the public cap.")
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, engine.FRRApplyMaxBytes+1))
		if err != nil {
			problem(w, r, 400, errorCategoryFromCode("invalid_request"), "invalid_request", "Could not read FRR confirm payload.")
			return
		}
		if len(body) > engine.FRRApplyMaxBytes {
			problem(w, r, 413, errorCategoryFromCode("payload_too_large"), "payload_too_large", "FRR confirm payload exceeds the public cap.")
			return
		}
		data, err := h.engine.FRRConfirm(r.Context(), identity.ForwardedToken(h.assertionKey, user), body)
		if err != nil {
			problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", "Privileged Agent is unavailable or returned incompatible state.")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(200)
		_, _ = w.Write(data)
		return
	}
	if r.URL.Path == "/api/v1/frr/rollback" {
		// DV09 production-path: rollback to previous.
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			problem(w, r, 405, errorCategoryFromCode("method_not_allowed"), "method_not_allowed", "FRR rollback endpoint accepts POST only.")
			return
		}
		body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<16))
		data, err := h.engine.FRRRollback(r.Context(), identity.ForwardedToken(h.assertionKey, user), body)
		if err != nil {
			problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", "Privileged Agent is unavailable or returned incompatible state.")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(200)
		_, _ = w.Write(data)
		return
	}
	if r.URL.Path == "/api/v1/ztp/issue" || r.URL.Path == "/api/v1/ztp/redeem" {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			problem(w, r, 405, errorCategoryFromCode("method_not_allowed"), "method_not_allowed", "ZTP endpoint accepts POST only.")
			return
		}
		if r.ContentLength > engine.ZTPMaxBytes {
			problem(w, r, 413, errorCategoryFromCode("payload_too_large"), "payload_too_large", "ZTP payload exceeds the public cap.")
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, engine.ZTPMaxBytes+1))
		if err != nil {
			problem(w, r, 400, errorCategoryFromCode("invalid_request"), "invalid_request", "Could not read ZTP payload.")
			return
		}
		if len(body) > engine.ZTPMaxBytes {
			problem(w, r, 413, errorCategoryFromCode("payload_too_large"), "payload_too_large", "ZTP payload exceeds the public cap.")
			return
		}
		var data []byte
		if r.URL.Path == "/api/v1/ztp/issue" {
			data, err = h.engine.ZTPIssue(r.Context(), body)
		} else {
			data, err = h.engine.ZTPRedeem(r.Context(), body)
		}
		if err != nil {
			problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", "Privileged Agent is unavailable or returned incompatible state.")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(200)
		_, _ = w.Write(data)
		return
	}
	if r.URL.Path == "/api/v1/backup" && r.Method == http.MethodPost {
		body, err := io.ReadAll(io.LimitReader(r.Body, 16<<10))
		if err != nil {
			problem(w, r, 400, errorCategoryFromCode("invalid_request"), "invalid_request", "Could not read export request.")
			return
		}
		status, data, contentType, err := h.engine.BackupExport(r.Context(), http.MethodPost, "", body)
		if err != nil {
			problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", err.Error())
			return
		}
		w.Header().Set("Content-Type", contentType)
		w.WriteHeader(status)
		if len(data) > 0 {
			_, _ = w.Write(data)
		}
		return
	}
	if r.URL.Path == "/api/v1/backup/import" && r.Method == http.MethodPost {
		body, err := io.ReadAll(io.LimitReader(r.Body, engine.BackupEnvelopeMaxBytes+1))
		if err != nil || len(body) > engine.BackupEnvelopeMaxBytes {
			problem(w, r, 413, errorCategoryFromCode("payload_too_large"), "payload_too_large", "Envelope exceeds the public cap.")
			return
		}
		status, data, contentType, err := h.engine.BackupRestoreOp(r.Context(), http.MethodPost, "/api/v1/backup/import", body)
		if err != nil {
			problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", err.Error())
			return
		}
		w.Header().Set("Content-Type", contentType)
		w.WriteHeader(status)
		if len(data) > 0 {
			_, _ = w.Write(data)
		}
		return
	}
	if r.URL.Path == "/api/v1/backup/recover" && r.Method == http.MethodPost {
		body, err := io.ReadAll(io.LimitReader(r.Body, engine.BackupRestoreMaxBytes+1))
		if err != nil || len(body) > engine.BackupRestoreMaxBytes {
			problem(w, r, 400, errorCategoryFromCode("invalid_request"), "invalid_request", "Could not read recovery payload.")
			return
		}
		status, data, contentType, err := h.engine.BackupRestoreOp(r.Context(), http.MethodPost, "/api/v1/backup/recover", body)
		if err != nil {
			problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", err.Error())
			return
		}
		w.Header().Set("Content-Type", contentType)
		w.WriteHeader(status)
		if len(data) > 0 {
			_, _ = w.Write(data)
		}
		return
	}
	if r.URL.Path == "/api/v1/backup/download" {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", "GET")
			problem(w, r, 405, errorCategoryFromCode("method_not_allowed"), "method_not_allowed", "Backup download accepts GET only.")
			return
		}
		status, data, contentType, err := h.engine.BackupExport(r.Context(), http.MethodGet, r.URL.RawQuery, nil)
		if err != nil {
			problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", err.Error())
			return
		}
		w.Header().Set("Content-Type", contentType)
		w.WriteHeader(status)
		if len(data) > 0 {
			_, _ = w.Write(data)
		}
		return
	}
	if r.URL.Path == "/api/v1/backup" {
		// G06: only the bounded query keys (id) are
		// whitelisted; everything else is rejected before
		// reaching the Agent so callers cannot smuggle
		// additional parameters.
		id := ""
		for k, vs := range r.URL.Query() {
			if k != "id" {
				problem(w, r, 400, errorCategoryFromCode("invalid_request"), "invalid_request", "Backup endpoint accepts only the id query parameter.")
				return
			}
			if len(vs) > 0 {
				id = vs[0]
			}
		}
		data, err := h.engine.Backup(r.Context(), id)
		if err != nil {
			problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", "Privileged Agent is unavailable or returned incompatible state.")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(200)
		_, _ = w.Write(data)
		return
	}
	if r.URL.Path == "/api/v1/backup/restore" {
		// DV08 production-path: the public route
		// reaches the Agent's BackupRestoreHost,
		// which drives the production Executor +
		// JournalStore. The API carries the body
		// verbatim (already canonical JSON from the
		// caller); the Agent owns the lifecycle and
		// the durable journal entry.
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			problem(w, r, 405, errorCategoryFromCode("method_not_allowed"), "method_not_allowed", "Restore endpoint accepts POST only.")
			return
		}
		if r.ContentLength > engine.BackupRestoreMaxBytes {
			problem(w, r, 413, errorCategoryFromCode("payload_too_large"), "payload_too_large", "Restore payload exceeds the public cap.")
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, engine.BackupRestoreMaxBytes+1))
		if err != nil {
			problem(w, r, 400, errorCategoryFromCode("invalid_request"), "invalid_request", "Could not read restore payload.")
			return
		}
		if len(body) > engine.BackupRestoreMaxBytes {
			problem(w, r, 413, errorCategoryFromCode("payload_too_large"), "payload_too_large", "Restore payload exceeds the public cap.")
			return
		}
		data, err := h.engine.BackupRestore(r.Context(), body)
		if err != nil {
			if errors.Is(err, engine.ErrInvalidRestore) {
				problem(w, r, 400, errorCategoryFromCode("invalid_request"), "invalid_request", "Restore requires logical IDs, selected relative targets and an expected revision.")
				return
			}
			if errors.Is(err, state.ErrConflict) || errors.Is(err, state.ErrPending) {
				problem(w, r, 409, errorCategoryFromCode("revision_conflict"), "revision_conflict", "Restore admission conflicts with current configuration.")
				return
			}
			if errors.Is(err, engine.ErrRestoreRefused) {
				problem(w, r, 422, errorCategoryFromCode("restore_refused"), "restore_refused", "Restore was rejected or rolled back.")
				return
			}
			problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", "Privileged Agent is unavailable or returned incompatible state.")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(200)
		_, _ = w.Write(data)
		return
	}
	// Do not return an unrelated, successful overview for a missing dispatcher.
	if r.URL.Path != "/api/v1/overview" {
		problem(w, r, 404, errorCategoryFromCode("not_found"), "not_found", "Unknown API operation.")
		return
	}
	data, err := h.engine.Overview(r.Context())
	if err != nil {
		problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", "Privileged Agent is unavailable or returned incompatible state.")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(200)
	_, _ = w.Write(data)
}
func (h *Handler) serveWeb(w http.ResponseWriter, r *http.Request) {
	clean := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if clean == "." || clean == "" {
		clean = "index.html"
	}
	// os.Root prevents symlinks in the asset tree escaping the immutable release.
	f, err := h.webRoot.Open(filepath.FromSlash(clean))
	if err == nil {
		info, e := f.Stat()
		_ = f.Close()
		if e != nil || info.IsDir() {
			problem(w, r, 404, errorCategoryFromCode("not_found"), "not_found", "Asset not found.")
			return
		}
		h.web.ServeHTTP(w, r)
		return
	}
	if !errors.Is(err, os.ErrNotExist) || path.Ext(clean) != "" || strings.HasPrefix(clean, "assets/") {
		problem(w, r, 404, errorCategoryFromCode("not_found"), "not_found", "Asset not found.")
		return
	}
	// Only extensionless frontend navigation gets the SPA entry document.
	index, e := h.webRoot.Open("index.html")
	if e != nil {
		problem(w, r, 503, errorCategoryFromCode("ui_unavailable"), "ui_unavailable", "Dashboard build is unavailable.")
		return
	}
	defer index.Close()
	info, e := index.Stat()
	if e != nil {
		problem(w, r, 503, errorCategoryFromCode("ui_unavailable"), "ui_unavailable", "Dashboard build is unavailable.")
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	http.ServeContent(w, r, "index.html", info.ModTime(), index)
}
func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

// problem emits a structured JSON error response (G15). The
// error envelope carries a stable category, a human-readable
// message that is safe for log/audit but never carries
// secrets, and a per-call request id that ties every error
// back to a single observation. UI/CLI localise the message
// by category; the category itself is language-neutral.
func problem(w http.ResponseWriter, r *http.Request, status int, category ErrorCategory, code, message string) {
	requestID := r.Header.Get("X-Request-Id")
	if requestID == "" {
		requestID = newRequestID()
	}
	w.Header().Set("X-Request-Id", requestID)
	writeJSON(w, status, map[string]any{
		"error": map[string]any{
			"category":  category,
			"code":      code,
			"message":   message,
			"requestId": requestID,
		},
	})
}

func newRequestID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "duckos-err"
	}
	return hex.EncodeToString(b[:])
}

// handleWireGuardProxy proxies the public /api/v1/wireguard/*
// surface to the privileged Agent
// /agent/v1/wireguard/wireguard/v1/* IPC through
// Engine.WireGuardProxy. The handler is the canonical
// bridge between the public loopback and the Agent's
// ConfigureNetwork-gated mutation surface.
//
// DV04-WG production-path contract:
//
//	PUBLIC -> handleWireGuardProxy -> Engine.WireGuardProxy
//	       -> Agent /agent/v1/wireguard/wireguard/v1/*
//	       -> WireguardHost -> wireguard.API ->
//	       KernelAdapter -> /sbin/ip + /usr/bin/wg
func (h *Handler) handleWireGuardProxy(w http.ResponseWriter, r *http.Request, token string) {
	if r.ContentLength > 1<<20 {
		problem(w, r, 413, errorCategoryFromCode("payload_too_large"), "payload_too_large", "WireGuard payload exceeds 1 MiB.")
		return
	}
	var body io.Reader
	if r.Body != nil {
		body = io.LimitReader(r.Body, 1<<20)
	}
	status, data, contentType, err := h.engine.WireGuardProxy(r.Context(), r.Method, r.URL.Path, r.URL.RawQuery, token, body)
	if err != nil {
		problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", err.Error())
		return
	}
	if contentType != "" {
		w.Header().Set("Content-Type", contentType)
	} else {
		w.Header().Set("Content-Type", "application/json")
	}
	w.WriteHeader(status)
	if len(data) > 0 {
		_, _ = w.Write(data)
	}
}

// handleXrayProxy proxies the public /api/v1/xray/*
// surface to the privileged Agent
// /agent/v1/xray/xray/v1/* IPC through Engine.XrayProxy.
//
// DV04-XRAY production-path contract:
//
//	PUBLIC -> handleXrayProxy -> Engine.XrayProxy
//	       -> Agent /agent/v1/xray/xray/v1/* -> XrayHost
//	       -> xray.API -> RenderConfig + Runtime.Apply
//	       -> /tmp/duckos-test/xray/xray run -c <path>
func (h *Handler) handleXrayProxy(w http.ResponseWriter, r *http.Request, token, nodeCredential, nodePeer string) {
	if r.ContentLength > 1<<20 {
		problem(w, r, 413, errorCategoryFromCode("payload_too_large"), "payload_too_large", "Xray payload exceeds 1 MiB.")
		return
	}
	var body io.Reader
	if r.Body != nil {
		body = io.LimitReader(r.Body, 1<<20)
	}
	status, data, contentType, err := h.engine.XrayProxy(r.Context(), r.Method, r.URL.Path, r.URL.RawQuery, token, nodeCredential, nodePeer, body)
	if err != nil {
		problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", err.Error())
		return
	}
	if contentType != "" {
		w.Header().Set("Content-Type", contentType)
	} else {
		w.Header().Set("Content-Type", "application/json")
	}
	w.WriteHeader(status)
	if len(data) > 0 {
		_, _ = w.Write(data)
	}
}

// handleVaultProxy proxies the public /api/v1/vault/*
// request to the privileged Agent
// /agent/v1/vault/vault/v1/* IPC through Engine.VaultProxy.
//
// DV04-VAULT production-path contract:
//
//	PUBLIC -> handleVaultProxy -> Engine.VaultProxy
//	        -> Agent /agent/v1/vault/vault/v1/* -> VaultHost
//	        -> vault.API -> VaultLifecycle.Put / List / Revoke
//
// The handler never reads the request body itself; the body is
// forwarded to the Agent unchanged. Secret bytes that reach
// the Agent are wiped before the Agent returns the Reference
// (see internal/vault/api.go). The handler enforces the Owner
// (secrets.write) permission at the Agent boundary, so this
// layer only needs to keep the public envelope intact.
func (h *Handler) handleVaultProxy(w http.ResponseWriter, r *http.Request, token string) {
	// Bounded body. The vault handler re-bounds at 16 KiB; this
	// guard short-circuits oversized requests at the public
	// boundary so we do not waste an Agent round-trip.
	if r.ContentLength > 16<<10 {
		problem(w, r, 413, errorCategoryFromCode("payload_too_large"), "payload_too_large", "Vault payload exceeds 16 KiB.")
		return
	}
	var body io.Reader
	if r.Body != nil {
		body = io.LimitReader(r.Body, 16<<10)
	}
	status, data, contentType, err := h.engine.VaultProxy(r.Context(), r.Method, r.URL.Path, r.URL.RawQuery, token, body)
	if err != nil {
		problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", err.Error())
		return
	}
	if contentType != "" {
		w.Header().Set("Content-Type", contentType)
	} else {
		w.Header().Set("Content-Type", "application/json")
	}
	w.WriteHeader(status)
	if len(data) > 0 {
		_, _ = w.Write(data)
	}
}

// handleSpeedLabProxy proxies the public /api/v1/speedlab/*
// request to the privileged Agent /agent/v1/speedlab/* IPC
// through Engine.SpeedLabProxy.
//
// DV04-SPEEDLAB production-path contract:
//
//	PUBLIC -> handleSpeedLabProxy -> Engine.SpeedLabProxy
//	        -> Agent /agent/v1/speedlab/speedlab/v1/* -> SpeedLabHost
//	        -> speedlab.Manager -> LinuxHost
//
// The public API never opens a network connection itself;
// only the Agent collector is allowed to dial.
func (h *Handler) handleSpeedLabProxy(w http.ResponseWriter, r *http.Request, token string) {
	// Bounded body. The speedlab handler re-bounds at 4 KiB;
	// this guard short-circuits oversized requests at the
	// public boundary so we do not waste an Agent round-trip.
	if r.ContentLength > 4<<10 {
		problem(w, r, 413, errorCategoryFromCode("payload_too_large"), "payload_too_large", "Speed Lab payload exceeds 4 KiB.")
		return
	}
	var body io.Reader
	if r.Body != nil {
		body = io.LimitReader(r.Body, 4<<10)
	}
	status, data, contentType, err := h.engine.SpeedLabProxy(r.Context(), r.Method, r.URL.Path, token, body)
	if err != nil {
		problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", err.Error())
		return
	}
	if contentType != "" {
		w.Header().Set("Content-Type", contentType)
	} else {
		w.Header().Set("Content-Type", "application/json")
	}
	w.WriteHeader(status)
	if len(data) > 0 {
		_, _ = w.Write(data)
	}
}

// handleDhcpProxy proxies the public /api/v1/dhcp/* request
// to the privileged Agent /agent/v1/dhcp/* IPC through
// Engine.DhcpProxy.
//
// beta.4 production-path contract:
//
//	PUBLIC -> handleDhcpProxy -> Engine.DhcpProxy
//	        -> Agent /agent/v1/dhcp/dhcp/v1/leases -> DhcpHost
//	        -> dnsmasq lease file (read-only)
func (h *Handler) handleDhcpProxy(w http.ResponseWriter, r *http.Request, token string) {
	if r.ContentLength > 64<<10 {
		problem(w, r, 413, errorCategoryFromCode("payload_too_large"), "payload_too_large", "DHCP payload exceeds 64 KiB.")
		return
	}
	var body io.Reader
	if r.Body != nil {
		body = io.LimitReader(r.Body, 64<<10)
	}
	status, data, contentType, err := h.engine.DhcpProxy(r.Context(), r.Method, r.URL.Path, token, body)
	if err != nil {
		problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", err.Error())
		return
	}
	if contentType != "" {
		w.Header().Set("Content-Type", contentType)
	} else {
		w.Header().Set("Content-Type", "application/json")
	}
	w.WriteHeader(status)
	if len(data) > 0 {
		_, _ = w.Write(data)
	}
}

// handleFirewallProxy proxies the public /api/v1/firewall/*
// request to the Agent IPC. Read-only: the owned-table
// snapshot only.
func (h *Handler) handleFirewallProxy(w http.ResponseWriter, r *http.Request, token string) {
	if r.ContentLength > 64<<10 {
		problem(w, r, 413, errorCategoryFromCode("payload_too_large"), "payload_too_large", "Firewall payload exceeds 64 KiB.")
		return
	}
	var body io.Reader
	if r.Body != nil {
		body = io.LimitReader(r.Body, 64<<10)
	}
	status, data, contentType, err := h.engine.FirewallProxy(r.Context(), r.Method, r.URL.Path, token, body)
	if err != nil {
		problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", err.Error())
		return
	}
	if contentType != "" {
		w.Header().Set("Content-Type", contentType)
	} else {
		w.Header().Set("Content-Type", "application/json")
	}
	w.WriteHeader(status)
	if len(data) > 0 {
		_, _ = w.Write(data)
	}
}

// handleWanProxy proxies the public /api/v1/wan/* request to
// the Agent IPC (staging + observation; apply refused
// upstream with 501).
// handlePortalProxy forwards /api/v1/portal* to the Agent portal
// surface. Reads require Observe; mutations are authorized by the
// Agent against ConfigureNetwork / ManageGuests.
func (h *Handler) handlePortalProxy(w http.ResponseWriter, r *http.Request, token string) {
	if r.ContentLength > 64<<10 {
		problem(w, r, 413, errorCategoryFromCode("payload_too_large"), "payload_too_large", "Portal payload exceeds 64 KiB.")
		return
	}
	var body io.Reader
	if r.Body != nil {
		body = io.LimitReader(r.Body, 64<<10)
	}
	status, data, contentType, err := h.engine.PortalProxy(r.Context(), r.Method, r.URL.Path, token, body)
	if err != nil {
		problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", err.Error())
		return
	}
	if contentType != "" {
		w.Header().Set("Content-Type", contentType)
	} else {
		w.Header().Set("Content-Type", "application/json")
	}
	w.WriteHeader(status)
	if len(data) > 0 {
		_, _ = w.Write(data)
	}
}

// handleWifiProxy forwards /api/v1/wifi* to the Agent Wi-Fi surface.
// GET status is the read surface; PUT topology and POST apply are
// authorized by the Agent against the forwarded operator identity
// (ConfigureNetwork). The plan upload is capped at 32 KiB.
func (h *Handler) handleWifiProxy(w http.ResponseWriter, r *http.Request, token string) {
	const maxBytes = 32 << 10
	if r.ContentLength > maxBytes {
		problem(w, r, 413, errorCategoryFromCode("payload_too_large"), "payload_too_large", "Wi-Fi plan exceeds 32 KiB.")
		return
	}
	if r.URL.RawQuery != "" || r.URL.ForceQuery || r.URL.RawPath != "" {
		problem(w, r, 400, "validation", "invalid_request", "Radio operation must use a canonical path without query parameters.")
		return
	}
	var body io.Reader
	if r.Body != nil {
		raw, err := io.ReadAll(io.LimitReader(r.Body, maxBytes+1))
		if err != nil || len(raw) > maxBytes {
			problem(w, r, 413, "validation", "payload_too_large", "Radio payload exceeds bound.")
			return
		}
		if len(raw) > 0 {
			body = bytes.NewReader(raw)
		}
	}
	status, data, contentType, err := h.engine.WifiProxy(r.Context(), r.Method, r.URL.Path, token, body)
	if err != nil {
		problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", err.Error())
		return
	}
	if contentType != "" {
		w.Header().Set("Content-Type", contentType)
	} else {
		w.Header().Set("Content-Type", "application/json")
	}
	w.WriteHeader(status)
	if len(data) > 0 {
		_, _ = w.Write(data)
	}
}

// handleCellularProxy forwards /api/v1/cellular* to the Agent
// cellular surface. GET status is the read surface; plan/connect/
// disconnect are authorized by the Agent against the forwarded
// operator identity (ConfigureNetwork).
func (h *Handler) handleCellularProxy(w http.ResponseWriter, r *http.Request, token string) {
	const maxBytes = 32 << 10
	if r.ContentLength > maxBytes {
		problem(w, r, 413, errorCategoryFromCode("payload_too_large"), "payload_too_large", "Cellular plan exceeds 32 KiB.")
		return
	}
	if r.URL.RawQuery != "" || r.URL.ForceQuery || r.URL.RawPath != "" {
		problem(w, r, 400, "validation", "invalid_request", "Radio operation must use a canonical path without query parameters.")
		return
	}
	var body io.Reader
	if r.Body != nil {
		raw, err := io.ReadAll(io.LimitReader(r.Body, maxBytes+1))
		if err != nil || len(raw) > maxBytes {
			problem(w, r, 413, "validation", "payload_too_large", "Radio payload exceeds bound.")
			return
		}
		if len(raw) > 0 {
			body = bytes.NewReader(raw)
		}
	}
	status, data, contentType, err := h.engine.CellularProxy(r.Context(), r.Method, r.URL.Path, token, body)
	if err != nil {
		problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", err.Error())
		return
	}
	if contentType != "" {
		w.Header().Set("Content-Type", contentType)
	} else {
		w.Header().Set("Content-Type", "application/json")
	}
	w.WriteHeader(status)
	if len(data) > 0 {
		_, _ = w.Write(data)
	}
}

// handleDDNSProxy forwards /api/v1/ddns* to the Agent DDNS surface.
// GET status is the read surface; record writes and update runs are
// authorized by the Agent against the forwarded operator identity.
func (h *Handler) handleDDNSProxy(w http.ResponseWriter, r *http.Request, token string) {
	const maxBytes = 16 << 10
	if r.ContentLength > maxBytes {
		problem(w, r, 413, errorCategoryFromCode("payload_too_large"), "payload_too_large", "DDNS payload exceeds 16 KiB.")
		return
	}
	if r.URL.ForceQuery || r.URL.RawPath != "" {
		problem(w, r, 400, "validation", "invalid_request", "DDNS operation must use a canonical path.")
		return
	}
	var body io.Reader
	if r.Body != nil {
		raw, err := io.ReadAll(io.LimitReader(r.Body, maxBytes+1))
		if err != nil || len(raw) > maxBytes {
			problem(w, r, 413, "validation", "payload_too_large", "DDNS payload exceeds bound.")
			return
		}
		if len(raw) > 0 {
			body = bytes.NewReader(raw)
		}
	}
	status, data, contentType, err := h.engine.DDNSProxy(r.Context(), r.Method, r.URL.Path, token, body)
	if err != nil {
		problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", err.Error())
		return
	}
	if contentType != "" {
		w.Header().Set("Content-Type", contentType)
	} else {
		w.Header().Set("Content-Type", "application/json")
	}
	w.WriteHeader(status)
	if len(data) > 0 {
		_, _ = w.Write(data)
	}
}

// handleHotelProxy forwards /api/v1/hotel* to the Agent surface.
func (h *Handler) handleHotelProxy(w http.ResponseWriter, r *http.Request, token string) {
	if r.ContentLength > 32<<10 {
		problem(w, r, 413, errorCategoryFromCode("payload_too_large"), "payload_too_large", "Hotel payload exceeds 32 KiB.")
		return
	}
	var body io.Reader
	if r.Body != nil {
		body = io.LimitReader(r.Body, 32<<10)
	}
	status, data, contentType, err := h.engine.HotelProxy(r.Context(), r.Method, r.URL.Path, token, body)
	if err != nil {
		problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", err.Error())
		return
	}
	if contentType != "" {
		w.Header().Set("Content-Type", contentType)
	} else {
		w.Header().Set("Content-Type", "application/json")
	}
	w.WriteHeader(status)
	if len(data) > 0 {
		_, _ = w.Write(data)
	}
}

// handleVxlanProxy forwards /api/v1/vxlan* to the Agent surface
// (CA-008). Reads are Observe-gated and mutations ConfigureNetwork-
// gated by the coarse gate — exactly the Agent's own contract.
func (h *Handler) handleVxlanProxy(w http.ResponseWriter, r *http.Request, token string) {
	if r.ContentLength > 64<<10 {
		problem(w, r, 413, errorCategoryFromCode("payload_too_large"), "payload_too_large", "VXLAN payload exceeds 64 KiB.")
		return
	}
	var body io.Reader
	if r.Body != nil {
		body = io.LimitReader(r.Body, 64<<10)
	}
	status, data, contentType, err := h.engine.VxlanProxy(r.Context(), r.Method, r.URL.Path, token, body)
	if err != nil {
		problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", err.Error())
		return
	}
	if contentType != "" {
		w.Header().Set("Content-Type", contentType)
	} else {
		w.Header().Set("Content-Type", "application/json")
	}
	w.WriteHeader(status)
	if len(data) > 0 {
		_, _ = w.Write(data)
	}
}

func (h *Handler) handleWanProxy(w http.ResponseWriter, r *http.Request, token string) {
	if r.ContentLength > 64<<10 {
		problem(w, r, 413, errorCategoryFromCode("payload_too_large"), "payload_too_large", "WAN payload exceeds 64 KiB.")
		return
	}
	var body io.Reader
	if r.Body != nil {
		body = io.LimitReader(r.Body, 64<<10)
	}
	status, data, contentType, err := h.engine.WanProxy(r.Context(), r.Method, r.URL.Path, token, body)
	if err != nil {
		problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", err.Error())
		return
	}
	if contentType != "" {
		w.Header().Set("Content-Type", contentType)
	} else {
		w.Header().Set("Content-Type", "application/json")
	}
	w.WriteHeader(status)
	if len(data) > 0 {
		_, _ = w.Write(data)
	}
}

// handleUPnPProxy proxies the public /api/v1/upnp/* request
// to the privileged Agent /agent/v1/upnp/* IPC through
// Engine.UPnPProxy.
//
// P065 production-path contract:
//
//	PUBLIC -> handleUPnPProxy -> Engine.UPnPProxy
//	       -> Agent /agent/v1/upnp/upnp/v1/* -> UPnPHost
//	       -> upnp.Runtime -> NftablesBackend
//
// The public API never opens a network listener or
// mutates nftables; only the Agent is allowed to.
func (h *Handler) handleUPnPProxy(w http.ResponseWriter, r *http.Request, token string) {
	if r.ContentLength > 4<<10 {
		problem(w, r, 413, errorCategoryFromCode("payload_too_large"), "payload_too_large", "UPnP payload exceeds 4 KiB.")
		return
	}
	var body io.Reader
	if r.Body != nil {
		body = io.LimitReader(r.Body, 4<<10)
	}
	status, data, contentType, err := h.engine.UPnPProxy(r.Context(), r.Method, r.URL.Path, token, body)
	if err != nil {
		problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", err.Error())
		return
	}
	if contentType != "" {
		w.Header().Set("Content-Type", contentType)
	} else {
		w.Header().Set("Content-Type", "application/json")
	}
	w.WriteHeader(status)
	if len(data) > 0 {
		_, _ = w.Write(data)
	}
}

// handleWakeProxy proxies the public /api/v1/wake/* request
// to the privileged Agent /agent/v1/wake/* IPC through
// Engine.WakeProxy.
//
// P065 production-path contract:
//
//	PUBLIC -> handleWakeProxy -> Engine.WakeProxy
//	        -> Agent /agent/v1/wake/wake/v1/* -> WakeHost
//	        -> wake.Manager -> standard WOL magic packet
//
// The public API never opens a raw socket; only the Agent
// is allowed to dial UDP/9.
func (h *Handler) handleWakeProxy(w http.ResponseWriter, r *http.Request, token string) {
	if r.ContentLength > 4<<10 {
		problem(w, r, 413, errorCategoryFromCode("payload_too_large"), "payload_too_large", "Wake payload exceeds 4 KiB.")
		return
	}
	var body io.Reader
	if r.Body != nil {
		body = io.LimitReader(r.Body, 4<<10)
	}
	status, data, contentType, err := h.engine.WakeProxy(r.Context(), r.Method, r.URL.Path, token, body)
	if err != nil {
		problem(w, r, 503, errorCategoryFromCode("agent_unavailable"), "agent_unavailable", err.Error())
		return
	}
	if contentType != "" {
		w.Header().Set("Content-Type", contentType)
	} else {
		w.Header().Set("Content-Type", "application/json")
	}
	w.WriteHeader(status)
	if len(data) > 0 {
		_, _ = w.Write(data)
	}
}
