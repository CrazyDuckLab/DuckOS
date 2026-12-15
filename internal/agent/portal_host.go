package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/identity"
	"github.com/CrazyDuckLab/DuckOS/internal/nftlaunch"
	"github.com/CrazyDuckLab/DuckOS/internal/persist"
	"github.com/CrazyDuckLab/DuckOS/internal/portal"
)

// PortalPath is the Agent IPC route prefix for the portal surface.
const PortalPath = "/agent/v1/portal"

// PortalTimeout bounds one portal IPC call.
const PortalTimeout = 8 * time.Second

var ErrPortalSafeApplyUnavailable = errors.New("portal: commit-confirmed configuration path unavailable")

// PortalNFT is the nft boundary the portal host consumes: the
// privileged launcher client contract (check, apply, readback).
type PortalNFT interface {
	Check(batch []byte) error
	Apply(batch []byte) error
	ListTableJSON(family, table string) ([]byte, error)
}

// productionPortalNFT adapts the launcher client.
type productionPortalNFT struct{ c *nftlaunch.Client }

func (p productionPortalNFT) Check(b []byte) error { return p.c.Check(b) }
func (p productionPortalNFT) Apply(b []byte) error { return p.c.Apply(b) }
func (p productionPortalNFT) ListTableJSON(f, t string) ([]byte, error) {
	return p.c.ListTableJSON(f, t)
}

// PortalHost owns the portal configuration, the session table, the
// walled-garden nft program and the portal HTTP page. Every mutation
// re-applies the program through the privileged launcher boundary;
// the session table persists atomically and survives restarts.
type PortalHost struct {
	configurationBlocked bool
	NetworkGuard         func(context.Context, portal.Config) error
	mu                   sync.Mutex
	opMu                 sync.Mutex
	writer               func(string, []byte) error
	degraded             error
	pageAddr             string
	dir                  string
	cfg                  portal.Config
	sessions             *portal.Sessions
	nft                  PortalNFT
	Access               UPnPAccess
	page                 *http.Server
	listen               string
	lastErr              string
}

// OpenPortalHost loads (or initializes) the portal state under dir
// and wires the launcher boundary. A missing configuration yields a
// disabled portal; nothing intercepts traffic until it is enabled.
func OpenPortalHost(dir string, nft PortalNFT, acc UPnPAccess) (*PortalHost, error) {
	if dir == "" || nft == nil {
		return nil, errors.New("portal: directory and nft boundary are required")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	h := &PortalHost{dir: dir, sessions: portal.NewSessions(), nft: nft, Access: acc}
	if err := discardGuestTemporary(filepath.Join(dir, "config.json")); err != nil {
		return nil, err
	}
	if err := discardGuestTemporary(filepath.Join(dir, "sessions.json")); err != nil {
		return nil, err
	}
	cfg, sessions, err := h.loadDocuments()
	if err != nil {
		return nil, err
	}
	h.cfg = cfg
	h.sessions = sessions

	return h, nil
}

func (h *PortalHost) loadDocuments() (portal.Config, *portal.Sessions, error) {
	var cfg portal.Config
	err := readGuestDocument(filepath.Join(h.dir, "config.json"), &cfg)
	if errors.Is(err, os.ErrNotExist) {
		cfg = portal.Config{SchemaVersion: portal.SchemaVersion, Enabled: false, InterfaceName: "duckguest0", InterfaceID: "guest", PortalPort: 8080, SessionTTL: "4h", MaxSessions: 256}
		raw, _ := json.Marshal(cfg)
		if err = h.write("config.json", raw); err != nil {
			return cfg, nil, err
		}
	} else if err != nil {
		return cfg, nil, err
	}
	if err = cfg.Validate(); err != nil {
		return cfg, nil, err
	}
	var store portal.Store
	err = readGuestDocument(filepath.Join(h.dir, "sessions.json"), &store)
	if errors.Is(err, os.ErrNotExist) {
		store = portal.Store{SchemaVersion: portal.SchemaVersion}
	} else if err != nil {
		return cfg, nil, err
	}
	if store.SchemaVersion != portal.SchemaVersion {
		return cfg, nil, errors.New("portal: unsupported session schema")
	}
	sessions, err := restorePortalSessions(store.Sessions, time.Now())
	return cfg, sessions, err
}
func restorePortalSessions(rows []portal.Session, now time.Time) (*portal.Sessions, error) {
	if len(rows) > portal.MaxSessions {
		return nil, errors.New("portal: oversized session table")
	}
	out := portal.NewSessions()
	seen := map[string]bool{}
	for _, row := range rows {
		ttl := row.ExpiresAt.Sub(row.AuthorizedAt)
		if seen[row.IP] || row.AuthorizedAt.IsZero() || row.AuthorizedAt.After(now) || ttl <= 0 || ttl > 24*time.Hour || len(row.MAC) > 32 {
			return nil, errors.New("portal: invalid stored session")
		}
		seen[row.IP] = true
		// Preserve absolute expiry, including across multiple restarts.
		if _, err := out.Authorize(row.IP, row.MAC, row.AuthorizedAt, ttl, portal.MaxSessions); err != nil {
			return nil, err
		}
	}
	out.Sweep(now)
	return out, nil
}
func (h *PortalHost) write(name string, raw []byte) error {
	writer := h.writer
	if writer == nil {
		writer = writeGuestDocument
	}
	return writer(filepath.Join(h.dir, name), raw)
}
func (h *PortalHost) saveConfigLocked() error {
	raw, err := json.Marshal(h.cfg)
	if err != nil {
		return err
	}
	return h.write("config.json", raw)
}
func (h *PortalHost) saveSessions(rows []portal.Session) error {
	raw, err := json.Marshal(portal.Store{SchemaVersion: portal.SchemaVersion, Sessions: rows})
	if err != nil {
		return err
	}
	return h.write("sessions.json", raw)
}

// applyProgram renders and applies the current program through the
// launcher boundary, then verifies the table exists by readback.
func (h *PortalHost) applyProgram(ctx context.Context) error {
	h.mu.Lock()
	cfg := h.cfg
	authorized := h.sessions.Snapshot(time.Now())
	if h.degraded != nil {
		authorized = nil
	}
	nft := h.nft
	h.mu.Unlock()
	if h.NetworkGuard != nil {
		if err := h.NetworkGuard(ctx, cfg); err != nil {
			return err
		}
	}
	program, err := portal.ProgramSessions(cfg, authorized, time.Now())
	if err != nil {
		return err
	}
	if err := nft.Check([]byte(program)); err != nil {
		return fmt.Errorf("portal: program rejected: %w", err)
	}
	if err := nft.Apply([]byte(program)); err != nil {
		return fmt.Errorf("portal: apply failed: %w", err)
	}
	if cfg.Enabled {
		raw, err := nft.ListTableJSON("inet", "duckos_portal")
		if err != nil || !strings.Contains(string(raw), "duckos_portal") {
			return errors.New("portal: readback did not observe the portal table")
		}
	}
	h.mu.Lock()
	if h.degraded == nil {
		h.lastErr = ""
	}
	h.mu.Unlock()
	return nil
}

// Configure replaces the portal configuration and re-applies the
// program. Persistence precedes the apply: a config that cannot be
// committed never reaches the kernel.
func (h *PortalHost) Configure(ctx context.Context, cfg portal.Config) error {
	h.opMu.Lock()
	defer h.opMu.Unlock()
	if h.configurationBlocked {
		return ErrPortalSafeApplyUnavailable
	}
	if h.NetworkGuard != nil {
		if err := h.NetworkGuard(ctx, cfg); err != nil {
			return err
		}
	}
	if err := cfg.Validate(); err != nil {
		return err
	}
	cfg.WalledGarden = append([]string(nil), cfg.WalledGarden...)
	h.mu.Lock()
	if h.degraded != nil {
		err := h.degraded
		h.mu.Unlock()
		return err
	}
	previous := h.cfg
	h.cfg = cfg
	if err := h.saveConfigLocked(); err != nil {
		if errors.Is(err, persist.ErrUncertain) {
			h.degraded = err
		} else {
			h.cfg = previous
		}
		h.mu.Unlock()
		if errors.Is(err, persist.ErrUncertain) {
			return h.restrictAfterFailure(ctx, err)
		}
		return err
	}
	h.mu.Unlock()
	err := h.applyProgram(ctx)
	if err == nil {
		err = h.syncPageListener()
	}
	if err == nil {
		return nil
	}
	// A failed kernel/listener operation must not become the saved desired
	// configuration on restart. A rollback failure is a degraded state.
	h.mu.Lock()
	h.cfg = previous
	saveErr := h.saveConfigLocked()
	h.mu.Unlock()
	rollbackCtx, cancel := context.WithTimeout(context.Background(), PortalTimeout)
	defer cancel()
	applyErr := h.applyProgram(rollbackCtx)
	listenErr := h.syncPageListener()
	if saveErr != nil || applyErr != nil || listenErr != nil {
		return h.restrictAfterFailure(rollbackCtx, errors.Join(err, saveErr, applyErr, listenErr))
	}
	h.mu.Lock()
	h.lastErr = err.Error()
	h.mu.Unlock()
	return err
}

func (h *PortalHost) AuthorizeSession(ctx context.Context, ip, mac string) (portal.Session, error) {
	h.opMu.Lock()
	defer h.opMu.Unlock()
	h.mu.Lock()
	if h.degraded != nil {
		err := h.degraded
		h.mu.Unlock()
		return portal.Session{}, err
	}
	cfg := h.cfg
	if !cfg.Enabled {
		h.mu.Unlock()
		return portal.Session{}, errors.New("portal: guest authorization requires an enabled portal")
	}
	before := h.sessions.Snapshot(time.Now())
	h.mu.Unlock()
	ttl, err := cfg.TTL()
	if err != nil {
		return portal.Session{}, err
	}
	next, err := restorePortalSessions(before, time.Now())
	if err != nil {
		return portal.Session{}, err
	}
	sess, err := next.Authorize(ip, mac, time.Now(), ttl, cfg.MaxSessions)
	if err != nil {
		return portal.Session{}, err
	}
	if err = h.saveSessions(next.Snapshot(time.Now())); err != nil {
		if errors.Is(err, persist.ErrUncertain) {
			return portal.Session{}, h.restrictAfterFailure(ctx, err)
		}
		return portal.Session{}, err
	}
	h.mu.Lock()
	h.sessions = next
	h.mu.Unlock()
	if err = h.applyProgram(ctx); err == nil {
		return sess, nil
	}
	// Restores a prior renewal as well as a newly added session.
	old, loadErr := restorePortalSessions(before, time.Now())
	saveErr := h.saveSessions(before)
	h.mu.Lock()
	if loadErr == nil {
		h.sessions = old
	}
	h.mu.Unlock()
	rollbackCtx, cancel := context.WithTimeout(context.Background(), PortalTimeout)
	defer cancel()
	applyErr := h.applyProgram(rollbackCtx)
	if loadErr != nil || saveErr != nil || applyErr != nil {
		return portal.Session{}, h.restrictAfterFailure(rollbackCtx, errors.Join(err, loadErr, saveErr, applyErr))
	}
	return portal.Session{}, err
}

func (h *PortalHost) RevokeSession(ctx context.Context, ip string) error {
	h.opMu.Lock()
	defer h.opMu.Unlock()
	h.mu.Lock()
	if h.degraded != nil {
		err := h.degraded
		h.mu.Unlock()
		return err
	}
	before := h.sessions.Snapshot(time.Now())
	h.mu.Unlock()
	next, err := restorePortalSessions(before, time.Now())
	if err != nil {
		return err
	}
	next.Revoke(ip)
	if err = h.saveSessions(next.Snapshot(time.Now())); err != nil {
		if errors.Is(err, persist.ErrUncertain) {
			return h.restrictAfterFailure(ctx, err)
		}
		return err
	}
	h.mu.Lock()
	h.sessions = next
	h.mu.Unlock()
	// Never re-grant a durably revoked session after a kernel failure.
	if err = h.applyProgram(ctx); err != nil {
		return h.restrictAfterFailure(ctx, err)
	}
	return nil
}
func (h *PortalHost) restrictAfterFailure(ctx context.Context, err error) error {
	h.mu.Lock()
	h.degraded = err
	h.lastErr = "portal: recovery required"
	h.mu.Unlock()
	// Keep the enabled guest guard but remove all grants. If the launcher
	// fails too, report it; no successful revocation/qualification is claimed.
	return errors.Join(err, h.applyProgram(ctx))
}

// Reconcile reloads exact durable documents and applies them before serving
// guests. It never infers a valid empty table from a failed read.
func (h *PortalHost) Reconcile(ctx context.Context) error {
	h.opMu.Lock()
	defer h.opMu.Unlock()
	cfg, sessions, err := h.loadDocuments()
	if err != nil {
		return h.restrictAfterFailure(ctx, err)
	}
	h.mu.Lock()
	h.cfg = cfg
	h.sessions = sessions
	h.degraded = nil
	h.mu.Unlock()
	if err = h.applyProgram(ctx); err != nil {
		return h.restrictAfterFailure(ctx, err)
	}
	if err = h.syncPageListener(); err != nil {
		return h.restrictAfterFailure(ctx, err)
	}
	return nil
}

// Run supervises expiry/readback; nft element deadlines enforce expiry even
// between ticks. The caller owns cancellation and must call Close on exit.
func (h *PortalHost) Run(ctx context.Context) {
	// Launchers start after Agent; retry startup without a service-order cycle.
	timer := time.NewTimer(time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			h.mu.Lock()
			needsRecovery := h.degraded != nil
			h.mu.Unlock()
			var err error
			if needsRecovery {
				err = h.Reconcile(ctx)
			} else {
				h.opMu.Lock()
				err = h.applyProgram(ctx)
				h.opMu.Unlock()
			}
			if err != nil {
				h.mu.Lock()
				h.lastErr = "portal: runtime reconciliation failed"
				h.mu.Unlock()
			}
			timer.Reset(30 * time.Second)
		}
	}
}
func (h *PortalHost) Close() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.page == nil {
		return nil
	}
	err := h.page.Close()
	h.page = nil
	h.pageAddr = ""
	return err
}

// Status is the read model served over IPC.
type PortalStatus struct {
	ConfigurationAvailable bool             `json:"configurationAvailable"`
	RecoveryRequired       bool             `json:"recoveryRequired"`
	Config                 portal.Config    `json:"config"`
	Sessions               []portal.Session `json:"sessions"`
	AuthorizedIP           []string         `json:"authorizedIps"`
	LastError              string           `json:"lastError,omitempty"`
	PageListening          bool             `json:"pageListening"`
}

func (h *PortalHost) Status() PortalStatus {
	h.mu.Lock()
	defer h.mu.Unlock()
	now := time.Now()
	sessions := h.sessions.Snapshot(now)
	if h.degraded != nil {
		sessions = nil
	}
	ips := make([]string, 0, len(sessions))
	for _, sess := range sessions {
		ips = append(ips, sess.IP)
	}
	cfg := h.cfg
	cfg.WalledGarden = append([]string(nil), cfg.WalledGarden...)
	return PortalStatus{ConfigurationAvailable: !h.configurationBlocked && h.degraded == nil, RecoveryRequired: h.degraded != nil, Config: cfg, Sessions: sessions, AuthorizedIP: ips, LastError: h.lastErr, PageListening: h.page != nil}
}

// syncPageListener starts or stops the local HTTP page according to
// the configuration. The page is the simple local guest access mode:
// a landing page whose only action grants the requesting source IP a
// session. It binds the loopback unless the operator set a LAN
// address via the listen parameter on OpenPortalHostWithListen.
func (h *PortalHost) syncPageListener() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	want := h.cfg.Enabled
	addr := h.listen
	if addr == "" {
		addr = fmt.Sprintf("127.0.0.1:%d", h.cfg.PortalPort)
	}
	if h.page != nil {
		if !want || h.pageAddr != addr {
			if err := h.page.Close(); err != nil {
				return err
			}
			h.page = nil
			h.pageAddr = ""
		} else {
			return nil
		}
	}
	if !want {
		return nil
	}
	mux := http.NewServeMux()
	host := h
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodPost {
			w.Header().Set("Allow", "GET, POST")
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		ip := clientIP(r)
		if r.Method == http.MethodPost {
			if _, err := host.AuthorizeSession(r.Context(), ip, ""); err != nil {
				w.WriteHeader(http.StatusInternalServerError)
				fmt.Fprint(w, "portal: authorization failed, try again")
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			fmt.Fprint(w, `<!doctype html><meta charset="utf-8"><title>DuckOS Guest</title><p>Access granted. This window can be closed.</p>`)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, `<!doctype html><meta charset="utf-8"><title>DuckOS Guest Access</title><h1>Guest network</h1><form method="post"><button type="submit">Connect</button></form>`)
	})
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		h.lastErr = "portal: page listener unavailable"
		return err
	}
	h.page = srv
	h.pageAddr = addr
	go func() { _ = srv.Serve(ln) }()
	return nil
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// ServeHTTP is the Agent IPC dispatcher for /agent/v1/portal:
//
//	GET    /portal/v1            -> status
//	PUT    /portal/v1/config     -> replace configuration
//	POST   /portal/v1/sessions   -> authorize {ip, mac?}
//	DELETE /portal/v1/sessions/{ip} -> revoke
func (h *PortalHost) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if h.Access == nil {
		problem(w, 503, "portal_unauthorized_surface")
		return
	}
	tail := strings.TrimPrefix(r.URL.EscapedPath(), PortalPath)
	tail = strings.Trim(tail, "/")
	if strings.HasPrefix(tail, "portal/v1/") {
		tail = strings.TrimPrefix(tail, "portal/v1/")
	}
	ctx, cancel := context.WithTimeout(r.Context(), PortalTimeout)
	defer cancel()
	readOnly := r.Method == http.MethodGet && tail == ""
	switch {
	case readOnly && tail == "":
		if !h.authorizeIPC(w, r, "observe") {
			return
		}
		writeJSONAgent(w, 200, h.Status())
	case r.Method == http.MethodPut && tail == "config":
		if !h.authorizeIPC(w, r, "configure") {
			return
		}
		if h.configurationBlocked {
			problem(w, 501, "portal_safe_apply_required")
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, 64<<10))
		if err != nil || len(body) > 64<<10 {
			problem(w, 400, "invalid_request")
			return
		}
		var cfg portal.Config
		if err := json.Unmarshal(body, &cfg); err != nil {
			problem(w, 400, "invalid_request")
			return
		}
		if err := h.Configure(ctx, cfg); err != nil {
			problem(w, 422, "invalid_config")
			return
		}
		writeJSONAgent(w, 200, map[string]string{"status": "ok"})
	case r.Method == http.MethodPost && tail == "sessions":
		if !h.authorizeIPC(w, r, "guests") {
			return
		}
		var req struct {
			IP  string `json:"ip"`
			MAC string `json:"mac"`
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, 4<<10))
		if err != nil || json.Unmarshal(body, &req) != nil || req.IP == "" {
			problem(w, 400, "invalid_request")
			return
		}
		sess, err := h.AuthorizeSession(ctx, req.IP, req.MAC)
		if err != nil {
			problem(w, 422, "session_refused")
			return
		}
		writeJSONAgent(w, 200, sess)
	case r.Method == http.MethodDelete && strings.HasPrefix(tail, "sessions/"):
		if !h.authorizeIPC(w, r, "guests") {
			return
		}
		ip := strings.TrimPrefix(tail, "sessions/")
		if ip == "" {
			problem(w, 400, "invalid_request")
			return
		}
		if err := h.RevokeSession(ctx, ip); err != nil {
			problem(w, 503, "portal_apply_failed")
			return
		}
		writeJSONAgent(w, 200, map[string]string{"status": "ok"})
	default:
		problem(w, 404, "unknown_operation")
	}
}

func (h *PortalHost) authorizeIPC(w http.ResponseWriter, r *http.Request, kind string) bool {
	v := r.Header.Get("Authorization")
	if len(v) < 7 || v[:7] != "Bearer " {
		problem(w, 401, "unauthorized")
		return false
	}
	perm := identity.Observe
	switch kind {
	case "configure":
		perm = identity.ConfigureNetwork
	case "guests":
		perm = identity.ManageGuests
	}
	if _, err := h.Access.Authorize(v[7:], perm); err != nil {
		problem(w, 403, "forbidden")
		return false
	}
	return true
}

func writeJSONAgent(w http.ResponseWriter, code int, v any) {
	data, err := json.Marshal(v)
	if err != nil {
		problem(w, 503, "portal_limit")
		return
	}
	w.WriteHeader(code)
	_, _ = w.Write(data)
}

// ProductionPortalNFT returns the launcher-backed nft boundary.
func ProductionPortalNFT() PortalNFT {
	return productionPortalNFT{c: nftlaunch.NewClient()}
}

// Production closes the direct PUT/preset path until it participates in the
// canonical network transaction. Tests may qualify components with fake peers;
// a successful immediate apply is not commit-confirmed Safe Apply.
func (h *PortalHost) RequireSafeApplyConfiguration() { h.configurationBlocked = true }

// ReadConfigJSON returns the persisted configuration bytes and its
// presence tri-state; an unreadable present document is an error so
// a rollback never guesses.
func (h *PortalHost) ReadConfigJSON() ([]byte, bool, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	path := filepath.Join(h.dir, "config.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, false, nil
		}
		return nil, false, err
	}
	return raw, true, nil
}

// ApplyConfiguration validates, persists and converges the portal to
// a candidate configuration through the launcher boundary. This is
// the journal adapter's trusted path: the legacy inline Configure
// stays blocked by RequireSafeApplyConfiguration.
func (h *PortalHost) ApplyConfiguration(ctx context.Context, cfg portal.Config) error {
	h.opMu.Lock()
	defer h.opMu.Unlock()
	if h.NetworkGuard != nil {
		if err := h.NetworkGuard(ctx, cfg); err != nil {
			return err
		}
	}
	if err := cfg.Validate(); err != nil {
		return err
	}
	cfg.WalledGarden = append([]string(nil), cfg.WalledGarden...)
	h.mu.Lock()
	if h.degraded != nil {
		err := h.degraded
		h.mu.Unlock()
		return err
	}
	h.cfg = cfg
	if err := h.saveConfigLocked(); err != nil {
		h.mu.Unlock()
		return fmt.Errorf("portal: configuration persist failed: %w", err)
	}
	h.mu.Unlock()
	return h.applyProgram(ctx)
}

// RestoreConfigJSON replays the captured configuration document and
// re-applies the program so the kernel matches the restored state.
// An absent previous configuration converges to a disabled portal.
func (h *PortalHost) RestoreConfigJSON(ctx context.Context, raw []byte, existed bool) error {
	h.opMu.Lock()
	defer h.opMu.Unlock()
	var cfg portal.Config
	if existed {
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&cfg); err != nil {
			return fmt.Errorf("portal: captured configuration is unreadable: %w", err)
		}
		if err := cfg.Validate(); err != nil {
			return fmt.Errorf("portal: captured configuration is invalid: %w", err)
		}
	} else {
		cfg = portal.Config{SchemaVersion: portal.SchemaVersion, Enabled: false, PortalPort: 8085, SessionTTL: "1h", MaxSessions: 64}
	}
	h.mu.Lock()
	if h.degraded != nil {
		err := h.degraded
		h.mu.Unlock()
		return err
	}
	h.cfg = cfg
	if err := h.saveConfigLocked(); err != nil {
		h.mu.Unlock()
		return fmt.Errorf("portal: restore persist failed: %w", err)
	}
	h.mu.Unlock()
	return h.applyProgram(ctx)
}
