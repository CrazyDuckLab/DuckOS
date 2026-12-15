// agent/diagjob_runner.go: the diagnostics job producer. The store
// and the read-only IPC projection existed, but nothing ever created
// a job. The runner executes the three log-backed kinds against the
// real journal through journalctl (the agent context may read it),
// stores a bounded, sanitized result, and refuses the remaining
// kinds honestly until their executors are wired.
package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os/exec"
	"strings"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/diagjob"
	"github.com/CrazyDuckLab/DuckOS/internal/identity"
)

// DiagRunMaxLines bounds one snapshot.
const DiagRunMaxLines = 200

// DiagRunTimeout bounds one journalctl call.
const DiagRunTimeout = 8 * time.Second

// DiagJobsPath is the Agent IPC route listing the jobs.
const DiagJobsPath = "/agent/v1/diagjobs"

// DiagJobsRunPath is the Agent IPC route to run a job.
const DiagJobsRunPath = "/agent/v1/diagjobs/run"

// diagJournalArgs maps the wired kinds to their real journal queries.
func diagJournalArgs(kind diagjob.JobKind) ([]string, bool) {
	switch kind {
	case diagjob.KindGenericLog:
		return []string{"journalctl", "-n", itoaDiag(DiagRunMaxLines), "--no-pager", "-q"}, true
	case diagjob.KindFirewallLog:
		return []string{"journalctl", "-k", "-n", itoaDiag(DiagRunMaxLines), "--no-pager", "-q"}, true
	case diagjob.KindDNSTrace:
		return []string{"journalctl", "-u", "dnsmasq", "-n", itoaDiag(DiagRunMaxLines), "--no-pager", "-q"}, true
	default:
		return nil, false
	}
}

func itoaDiag(n int) string {
	if n == 0 {
		return "0"
	}
	var b [8]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

// DiagJobRunnerHost extends the read-only host with a producer.
type DiagJobRunnerHost struct {
	*DiagJobHost
	Access UPnPAccess
	// Runner overrides the journalctl execution (tests).
	Runner interface {
		Run(ctx context.Context, name string, args ...string) ([]byte, error)
	}
}

// NewDiagJobRunnerHost wires the producer over the existing host.
func NewDiagJobRunnerHost(host *DiagJobHost, access UPnPAccess) *DiagJobRunnerHost {
	return &DiagJobRunnerHost{DiagJobHost: host, Access: access}
}

// RunJob executes one job kind against the real journal and stores
// the bounded result. Sanitization: lines longer than the model cap
// are cut, and obvious key=value secrets (password=, psk=) are
// redacted before storage.
func (h *DiagJobRunnerHost) RunJob(ctx context.Context, kind diagjob.JobKind, requestedBy string) (diagjob.Job, error) {
	args, wired := diagJournalArgs(kind)
	if !wired {
		return diagjob.Job{}, fmt.Errorf("diagjob: kind %s is not wired to an executor yet", kind)
	}
	var out []byte
	var err error
	if h.Runner != nil {
		rctx, rcancel := context.WithTimeout(ctx, DiagRunTimeout)
		defer rcancel()
		out, err = h.Runner.Run(rctx, args[0], args[1:]...)
	} else {
		ctx2, cancel := context.WithTimeout(ctx, DiagRunTimeout)
		defer cancel()
		cmd := exec.CommandContext(ctx2, args[0], args[1:]...)
		cmd.Env = []string{"PATH=/usr/bin:/usr/sbin:/bin:/sbin", "LANG=C", "LC_ALL=C"}
		out, err = cmd.Output()
	}
	now := time.Now().UTC()
	job := diagjob.Job{
		ID:          fmt.Sprintf("run-%s-%d", kind, now.UnixMilli()),
		Kind:        kind,
		Status:      diagjob.StatusSucceeded,
		RequestedBy: requestedBy,
		StartedAt:   now,
		EndedAt:     time.Now().UTC(),
		OutputLines: []string{},
	}
	if err != nil {
		job.Status = diagjob.StatusFailed
		job.Error = "journal read failed (context may not permit it)"
		if appendErr := h.Append(job); appendErr != nil {
			return job, appendErr
		}
		return job, errors.New(job.Error)
	}
	truncated := false
	for _, line := range strings.Split(string(out), "\n") {
		if len(job.OutputLines) >= DiagRunMaxLines {
			truncated = true
			break
		}
		job.OutputLines = append(job.OutputLines, diagSanitizeLine(line))
	}
	job.Truncated = truncated
	if appendErr := h.Append(job); appendErr != nil {
		return job, appendErr
	}
	return job, nil
}

// diagSanitizeLine cuts oversized lines and redacts obvious secret
// assignments before anything enters the stored journal.
func diagSanitizeLine(line string) string {
	const max = 512
	if len(line) > max {
		line = line[:max] + "…"
	}
	lower := strings.ToLower(line)
	for _, marker := range []string{"password=", "psk=", "sharedsecret="} {
		if idx := strings.Index(lower, marker); idx >= 0 {
			return line[:idx] + marker + "[redacted]"
		}
	}
	return line
}

// authorizeDiagRun gates the run action on ConfigureNetwork.
func (h *DiagJobRunnerHost) authorizeDiagRun(w http.ResponseWriter, r *http.Request) bool {
	if h.Access == nil {
		problem(w, 503, "diagrun_unauthorized_surface")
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

// ServeDiagJobsRun answers POST /agent/v1/diagjobs/run.
func (h *DiagJobRunnerHost) ServeDiagJobsRun(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if !h.authorizeDiagRun(w, r) {
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		problem(w, 405, "method_not_allowed")
		return
	}
	if r.ContentLength > 4<<10 {
		problem(w, 413, "diagrun_limit")
		return
	}
	var body struct {
		Kind        string `json:"kind"`
		RequestedBy string `json:"requestedBy"`
	}
	raw, err := readBoundedBody(r, 4<<10)
	if err != nil || jsonUnmarshalDiag(raw, &body) != nil || body.Kind == "" {
		problem(w, 400, "invalid_request")
		return
	}
	kind := diagjob.JobKind(body.Kind)
	if !kind.Valid() {
		problem(w, 422, "diagrun_invalid_kind")
		return
	}
	by := body.RequestedBy
	if by == "" {
		by = "operator"
	}
	if len(by) > 64 {
		by = by[:64]
	}
	job, err := h.RunJob(r.Context(), kind, by)
	if err != nil {
		writeJSONAgent(w, 502, map[string]any{"status": "run-failed", "reason": err.Error(), "job": job})
		return
	}
	writeJSONAgent(w, 200, job)
}

func jsonUnmarshalDiag(raw []byte, v any) error {
	return json.Unmarshal(raw, v)
}
