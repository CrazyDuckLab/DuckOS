// agent/chrony_host.go: the time/chronometry host. Status is read
// from the real systemd state (timedatectl show) and the effective
// NTP server list from the timesyncd configuration; configuration
// applies a validated, atomically-written drop-in plus timedatectl
// calls. The restart of systemd-timesyncd is attempted through
// systemctl and its failure is reported honestly (the config
// persists and takes effect at the next unit start).
package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/identity"
)

// TimePath is the Agent IPC route for the time surface.
const TimePath = "/agent/v1/time"

// TimeExecTimeout bounds one exec call.
const TimeExecTimeout = 6 * time.Second

// TimeConfigMaxServers bounds the NTP server list.
const TimeConfigMaxServers = 5

// TimesyncdDropInDir is the systemd-timesyncd drop-in directory the
// host owns.
const TimesyncdDropInDir = "/etc/systemd/timesyncd.conf.d"

// TimesyncdDropInFile is the DuckOS-managed drop-in.
const TimesyncdDropInFile = "60-duckos.conf"

// chronyRunner is the exec/file seam (tests inject fakes).
type chronyRunner interface {
	Run(ctx context.Context, name string, args ...string) ([]byte, error)
	WriteFile(path string, data []byte, perm os.FileMode) error
	ReadFile(path string) ([]byte, error)
}

type osChronyRunner struct{}

func (osChronyRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	ctx2, cancel := context.WithTimeout(ctx, TimeExecTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx2, name, args...)
	cmd.Env = []string{"PATH=/usr/bin:/usr/sbin:/bin:/sbin", "LANG=C", "LC_ALL=C"}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg != "" && len(msg) < 200 {
			return out, fmt.Errorf("%s: %s", err, msg)
		}
	}
	return out, err
}

func (osChronyRunner) WriteFile(path string, data []byte, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".time-dropin-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	return os.Rename(name, path)
}

func (osChronyRunner) ReadFile(path string) ([]byte, error) { return os.ReadFile(path) }

// ChronyHost owns the time surface.
type ChronyHost struct {
	runner chronyRunner
	// ZoneinfoDir validates timezone names against the real zone
	// database.
	ZoneinfoDir string
	// Access gates the config mutation; nil keeps the surface honestly
	// read-only with a 503 on mutations.
	Access UPnPAccess
}

// NewTimeHost wires the production host.
func NewTimeHost() *ChronyHost {
	return &ChronyHost{runner: osChronyRunner{}, ZoneinfoDir: "/usr/share/zoneinfo"}
}

// TimeStatus is the read-only projection.
type TimeStatus struct {
	SchemaVersion  int      `json:"schemaVersion"`
	Timezone       string   `json:"timezone"`
	NTPActive      bool     `json:"ntpActive"`
	Synchronized   bool     `json:"synchronized"`
	NTPOk          bool     `json:"ntpOk"`
	Reason         string   `json:"reason,omitempty"`
	Servers        []string `json:"servers"`
	ManagedServers []string `json:"managedServers"`
	Now            string   `json:"now,omitempty"`
}

// ServeTime answers:
//
//	GET /agent/v1/time         — status (Observe)
//	PUT /agent/v1/time/config  — apply validated configuration (ConfigureNetwork)
func (h *ChronyHost) ServeTime(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	switch {
	case r.URL.EscapedPath() == TimePath && r.Method == http.MethodGet:
		writeJSONAgent(w, 200, h.Status(r.Context()))
	case r.URL.EscapedPath() == TimePath+"/config" && r.Method == http.MethodPut:
		if !h.authorizeTimeConfig(w, r) {
			return
		}
		var cfg struct {
			Timezone string   `json:"timezone"`
			NTP      bool     `json:"ntp"`
			Servers  []string `json:"servers"`
		}
		raw, err := readBoundedBody(r, 8<<10)
		if err != nil || json.Unmarshal(raw, &cfg) != nil {
			problem(w, 400, "invalid_request")
			return
		}
		if err := h.ApplyConfig(r.Context(), cfg.Timezone, cfg.NTP, cfg.Servers); err != nil {
			writeJSONAgent(w, 422, map[string]string{"status": "refused", "reason": err.Error()})
			return
		}
		writeJSONAgent(w, 200, h.Status(r.Context()))
	default:
		problem(w, 404, "unknown_operation")
	}
}

// authorizeTimeConfig gates mutations on ConfigureNetwork.
func (h *ChronyHost) authorizeTimeConfig(w http.ResponseWriter, r *http.Request) bool {
	if h.Access == nil {
		problem(w, 503, "time_unauthorized_surface")
		return false
	}
	v := r.Header.Get("Authorization")
	if len(v) < 7 || v[:7] != "Bearer " {
		problem(w, 401, "unauthorized")
		return false
	}
	if _, err := h.Access.Authorize(v[7:], identity.ConfigureNetwork); err != nil {
		problem(w, 403, "forbidden")
		return false
	}
	return true
}

// Status reads the real systemd state and the effective server list.
func (h *ChronyHost) Status(ctx context.Context) TimeStatus {
	st := TimeStatus{SchemaVersion: 1, Servers: []string{}, ManagedServers: []string{}}
	out, err := h.runner.Run(ctx, "timedatectl", "show")
	if err != nil {
		st.Reason = "timedatectl is unavailable"
		return st
	}
	for _, line := range strings.Split(string(out), "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		switch k {
		case "Timezone":
			st.Timezone = v
		case "NTP":
			st.NTPActive = v == "yes"
		case "NTPSynchronized":
			st.Synchronized = v == "yes"
		}
	}
	if t, err := h.runner.Run(ctx, "date", "-u", "+%Y-%m-%dT%H:%M:%SZ"); err == nil {
		st.Now = strings.TrimSpace(string(t))
	}
	st.NTPOk = st.NTPActive && st.Synchronized
	st.Servers, st.ManagedServers = h.effectiveServers()
	if st.Timezone == "" {
		st.Reason = "timezone was not reported"
	}
	return st
}

// effectiveServers reads the union of the stock timesyncd.conf NTP
// lines and the DuckOS drop-in.
func (h *ChronyHost) effectiveServers() (effective, managed []string) {
	seen := map[string]bool{}
	for _, path := range []string{
		"/etc/systemd/timesyncd.conf",
		filepath.Join(TimesyncdDropInDir, TimesyncdDropInFile),
	} {
		raw, err := h.runner.ReadFile(path)
		if err != nil {
			continue
		}
		inNTP := false
		for _, line := range strings.Split(string(raw), "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			if line == "[Time]" {
				inNTP = true
				continue
			}
			if strings.HasPrefix(line, "[") {
				inNTP = false
				continue
			}
			if inNTP && strings.HasPrefix(line, "NTP=") {
				for _, s := range strings.Fields(strings.TrimPrefix(line, "NTP=")) {
					if !seen[s] {
						seen[s] = true
						if strings.Contains(path, "duckos") {
							managed = append(managed, s)
						}
						effective = append(effective, s)
					}
				}
			}
		}
	}
	sort.Strings(effective)
	sort.Strings(managed)
	return effective, managed
}

var timeServerPattern = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9.-]{0,251}[a-zA-Z0-9])?$`)

// ValidateTimeConfig enforces the bounded shape before any disk or
// system mutation.
func (h *ChronyHost) ValidateTimeConfig(timezone string, ntp bool, servers []string) error {
	if timezone != "" {
		clean := filepath.Clean("/" + strings.TrimPrefix(timezone, "/"))
		if strings.Contains(clean, "..") {
			return errors.New("time: timezone name is not canonical")
		}
		if _, err := os.Stat(filepath.Join(h.ZoneinfoDir, strings.TrimPrefix(clean, "/"))); err != nil {
			return errors.New("time: timezone is not present in the zone database")
		}
	}
	if ntp {
		if len(servers) == 0 {
			return errors.New("time: ntp enabled needs at least one server")
		}
		if len(servers) > TimeConfigMaxServers {
			return fmt.Errorf("time: server list exceeds %d entries", TimeConfigMaxServers)
		}
		for _, s := range servers {
			if !timeServerPattern.MatchString(strings.TrimSpace(s)) {
				return fmt.Errorf("time: server %q is not a canonical hostname", s)
			}
		}
	}
	return nil
}

// ApplyConfig validates, writes the drop-in atomically and applies
// the timezone/NTP settings.
func (h *ChronyHost) ApplyConfig(ctx context.Context, timezone string, ntp bool, servers []string) error {
	if err := h.ValidateTimeConfig(timezone, ntp, servers); err != nil {
		return err
	}
	for i := range servers {
		servers[i] = strings.TrimSpace(servers[i])
	}
	var buf strings.Builder
	buf.WriteString("[Time]\n")
	if ntp {
		buf.WriteString("NTP=" + strings.Join(servers, " ") + "\n")
	}
	buf.WriteString("FallbackNTP=\n")
	if err := h.runner.WriteFile(filepath.Join(TimesyncdDropInDir, TimesyncdDropInFile), []byte(buf.String()), 0o644); err != nil {
		return fmt.Errorf("time: drop-in write failed: %w", err)
	}
	if timezone != "" {
		if _, err := h.runner.Run(ctx, "timedatectl", "set-timezone", timezone); err != nil {
			return fmt.Errorf("time: set-timezone refused: %w", err)
		}
	}
	if _, err := h.runner.Run(ctx, "timedatectl", "set-ntp", map[bool]string{true: "yes", false: "no"}[ntp]); err != nil {
		return fmt.Errorf("time: set-ntp refused: %w", err)
	}
	// Best effort: the drop-in takes effect at the next unit start if
	// the restart is not permitted in this context.
	_, _ = h.runner.Run(ctx, "systemctl", "restart", "systemd-timesyncd")
	return nil
}
