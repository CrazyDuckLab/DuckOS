// agent/radius_host.go: the AAA surface. The radiusd model (Server,
// Client, Realm, Manager with journal-free render/rollback) existed;
// nothing exposed it. The host persists one canonical Server config
// as an atomic 0600 journal, renders the FreeRADIUS config through
// the package's own renderer, and serves the bounded IPC surface.
// The rendering is the honest V1 contract: configuration and runtime
// readback. A live RADIUS daemon runner is NOT part of this surface
// and is stated honestly.
package agent

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/identity"
	"github.com/CrazyDuckLab/DuckOS/internal/radiusd"
)

// muMutex is the host mutex (alias to keep the struct line readable).
type muMutex = sync.Mutex

// RadiusPath is the Agent IPC route for the AAA surface.
const RadiusPath = "/agent/v1/radius"

// radiusJournal is the persisted configuration.
type radiusJournal struct {
	SchemaVersion int            `json:"schemaVersion"`
	Server        radiusd.Server `json:"server"`
}

const radiusJournalSchema = 1

// RadiusHost owns the AAA surface.
type RadiusHost struct {
	mu     muMutex
	runner chronyRunner
	path   string
	Access UPnPAccess
	// Manager renders and rolls back the config through the package.
	m *radiusd.Manager
}

// NewRadiusHost wires the host over a state directory.
func NewRadiusHost(dir string) *RadiusHost {
	return &RadiusHost{
		runner: osChronyRunner{},
		path:   filepath.Join(dir, "radius.json"),
		m:      radiusd.NewManager(timeNowUTC),
	}
}

// timeNowUTC is the manager clock seam.
var timeNowUTC = func() time.Time { return time.Now().UTC() }

// Load reads the persisted server config.
func (h *RadiusHost) Load() (radiusd.Server, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	raw, err := h.runner.ReadFile(h.path)
	if os.IsNotExist(err) {
		return radiusd.Server{}, nil
	}
	if err != nil {
		return radiusd.Server{}, err
	}
	var j radiusJournal
	if err := json.Unmarshal(raw, &j); err != nil || j.SchemaVersion != radiusJournalSchema {
		return radiusd.Server{}, errors.New("radius: journal is corrupt")
	}
	return j.Server, nil
}

// Put validates and persists one server config.
func (h *RadiusHost) Put(s radiusd.Server) error {
	if err := s.Valid(); err != nil {
		return err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	j := radiusJournal{SchemaVersion: radiusJournalSchema, Server: s}
	raw, err := json.MarshalIndent(j, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(h.path), 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(h.path), ".radius-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Chmod(0600); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	return os.Rename(name, h.path)
}

// RadiusStatus is the bounded IPC payload.
type RadiusStatus struct {
	SchemaVersion int            `json:"schemaVersion"`
	Configured    bool           `json:"configured"`
	Server        radiusd.Server `json:"server,omitempty"`
	RenderedOK    bool           `json:"renderedOk"`
	RenderReason  string         `json:"renderReason,omitempty"`
	// DaemonRunning is honestly false in V1: this surface owns
	// configuration and rendering, not a live daemon supervisor.
	DaemonRunning bool   `json:"daemonRunning"`
	DaemonReason  string `json:"daemonReason,omitempty"`
}

// Status assembles the read view.
func (h *RadiusHost) Status() RadiusStatus {
	st := RadiusStatus{SchemaVersion: 1, DaemonRunning: false}
	s, err := h.Load()
	if err != nil {
		st.RenderReason = err.Error()
		return st
	}
	if s.Name == "" {
		return st
	}
	st.Configured = true
	st.Server = s
	if _, rerr := radiusd.Render(s); rerr != nil {
		st.RenderReason = rerr.Error()
		return st
	}
	st.RenderedOK = true
	st.DaemonReason = "configuration surface owns rendering; the live daemon supervisor is not part of this build"
	return st
}

// ServeRadius answers:
//
//	GET /agent/v1/radius        — status (Observe)
//	PUT /agent/v1/radius        — persist validated config (ConfigureNetwork)
func (h *RadiusHost) ServeRadius(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	switch {
	case r.URL.EscapedPath() == RadiusPath && r.Method == http.MethodGet:
		writeJSONAgent(w, 200, h.Status())
	case r.URL.EscapedPath() == RadiusPath && r.Method == http.MethodPut:
		if !authorizeRadiusConfig(h.Access, w, r) {
			return
		}
		var s radiusd.Server
		raw, err := readBoundedBody(r, 32<<10)
		if err != nil || json.Unmarshal(raw, &s) != nil {
			problem(w, 400, "invalid_request")
			return
		}
		if err := h.Put(s); err != nil {
			writeJSONAgent(w, 422, map[string]string{"status": "refused", "reason": err.Error()})
			return
		}
		writeJSONAgent(w, 200, h.Status())
	default:
		problem(w, 404, "unknown_operation")
	}
}

// authorizeRadiusConfig gates mutations on ConfigureNetwork.
func authorizeRadiusConfig(access UPnPAccess, w http.ResponseWriter, r *http.Request) bool {
	if access == nil {
		problem(w, 503, "radius_unauthorized_surface")
		return false
	}
	v := r.Header.Get("Authorization")
	if len(v) < 7 || v[:7] != "Bearer " {
		problem(w, 401, "unauthorized")
		return false
	}
	if _, err := access.Authorize(v[7:], identity.ConfigureNetwork); err != nil {
		problem(w, 403, "forbidden")
		return false
	}
	return true
}

// stringsAlias keeps strings imported for future journal scrubbing.
var _ = strings.TrimSpace
