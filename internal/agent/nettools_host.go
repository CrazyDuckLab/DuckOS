// agent/nettools_host.go: bounded network tools through the agent.
// ping and dig run with fixed argv against operator-supplied
// targets validated against the canonical host/IP shape; output is
// bounded, sanitized and stored as a diagnostics job (same store as
// P083). No secrets, no arbitrary argv; targets never reach a shell.
package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/diagjob"
	"github.com/CrazyDuckLab/DuckOS/internal/identity"
)

// NetToolsRunPath is the Agent IPC route for the tools.
const NetToolsRunPath = "/agent/v1/nettools/run"

// NetToolTimeout bounds one tool run.
const NetToolTimeout = 12 * time.Second

// NetToolMaxLines bounds the stored output.
const NetToolMaxLines = 120

// hostOrIPPattern accepts FQDNs and IP literals only.
var hostOrIPPattern = regexp.MustCompile(
	`^[a-zA-Z0-9]([a-zA-Z0-9.-]{0,251}[a-zA-Z0-9])?$`)

// NetToolsHost executes the bounded tool set.
type NetToolsHost struct {
	Store  *diagjob.Store
	Access UPnPAccess
	// Runner overrides exec (tests).
	Runner func(ctx context.Context, name string, args ...string) ([]byte, error)
}

// NewNetToolsHost wires the production host.
func NewNetToolsHost(store *diagjob.Store) *NetToolsHost {
	return &NetToolsHost{Store: store}
}

func (h *NetToolsHost) exec(ctx context.Context, name string, args ...string) ([]byte, error) {
	if h.Runner != nil {
		return h.Runner(ctx, name, args...)
	}
	ctx2, cancel := context.WithTimeout(ctx, NetToolTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx2, name, args...)
	cmd.Env = []string{"PATH=/usr/bin:/usr/sbin:/bin:/sbin", "LANG=C", "LC_ALL=C"}
	return cmd.Output()
}

// runTool executes one tool against a validated target.
func (h *NetToolsHost) runTool(ctx context.Context, tool, target string) (diagjob.Job, error) {
	if !hostOrIPPattern.MatchString(target) {
		return diagjob.Job{}, fmt.Errorf("nettools: target %q is not a canonical host or address", target)
	}
	if h.Store == nil {
		return diagjob.Job{}, errors.New("nettools: job store is not wired")
	}
	var args []string
	switch tool {
	case "ping":
		args = []string{"ping", "-c", "4", "-W", "2", target}
	case "dig":
		args = []string{"dig", "+time=2", "+tries=1", target}
	case "traceroute":
		args = []string{"traceroute", "-n", "-w", "1", "-q", "1", "-m", "15", target}
	default:
		return diagjob.Job{}, fmt.Errorf("nettools: tool %q is not supported", tool)
	}
	out, err := h.exec(ctx, args[0], args[1:]...)
	now := time.Now().UTC()
	job := diagjob.Job{
		ID:          fmt.Sprintf("tool-%s-%d", tool, now.UnixMilli()),
		Kind:        diagjob.KindGenericLog,
		Status:      diagjob.StatusSucceeded,
		RequestedBy: "nettools:" + tool,
		StartedAt:   now,
		EndedAt:     time.Now().UTC(),
		OutputLines: []string{},
		Tags:        []string{"nettools", tool, target},
	}
	if err != nil {
		// ping returns exit 1 when the target is unreachable; the
		// captured output is still the honest diagnostic, so a run
		// with output is stored as succeeded. A failure without
		// output (exec refused, timeout) is a failed job.
		if len(out) == 0 {
			job.Status = diagjob.StatusFailed
			job.Error = "tool execution failed"
			_ = h.Store.Append(job)
			return job, errors.New("nettools: tool execution failed")
		}
	}
	truncated := false
	for _, line := range strings.Split(string(out), "\n") {
		if len(job.OutputLines) >= NetToolMaxLines {
			truncated = true
			break
		}
		job.OutputLines = append(job.OutputLines, diagSanitizeLine(line))
	}
	job.Truncated = truncated
	_ = h.Store.Append(job)
	return job, nil
}

// ServeNetToolsRun answers POST /agent/v1/nettools/run.
func (h *NetToolsHost) ServeNetToolsRun(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if h.Access == nil {
		problem(w, 503, "nettools_unauthorized_surface")
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		problem(w, 405, "method_not_allowed")
		return
	}
	v := r.Header.Get("Authorization")
	if len(v) < 7 || v[:7] != "Bearer " {
		problem(w, 401, "unauthorized")
		return
	}
	if _, err := h.Access.Authorize(v[7:], identity.ConfigureNetwork); err != nil {
		problem(w, 403, "forbidden")
		return
	}
	if r.ContentLength > 4<<10 {
		problem(w, 413, "nettools_limit")
		return
	}
	var body struct {
		Tool   string `json:"tool"`
		Target string `json:"target"`
	}
	raw, err := readBoundedBody(r, 4<<10)
	if err != nil || json.Unmarshal(raw, &body) != nil || body.Tool == "" || body.Target == "" {
		problem(w, 400, "invalid_request")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), NetToolTimeout+time.Second)
	defer cancel()
	job, rerr := h.runTool(ctx, body.Tool, strings.TrimSpace(body.Target))
	if rerr != nil {
		writeJSONAgent(w, 422, map[string]any{"status": "refused", "reason": rerr.Error()})
		return
	}
	writeJSONAgent(w, 200, job)
}
