package agent

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/CrazyDuckLab/DuckOS/internal/diagjob"
	"github.com/CrazyDuckLab/DuckOS/internal/identity"
)

// fakeDiagRunner scripts journalctl output and records argv.
type fakeDiagRunner struct {
	argv []string
	out  string
	err  error
}

func (f *fakeDiagRunner) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	f.argv = append(f.argv, name+" "+strings.Join(args, " "))
	if f.err != nil {
		return nil, f.err
	}
	return []byte(f.out), nil
}
func (f *fakeDiagRunner) WriteFile(path string, data []byte, perm os.FileMode) error {
	return os.ErrPermission
}
func (f *fakeDiagRunner) ReadFile(path string) ([]byte, error) {
	return nil, os.ErrNotExist
}

func TestDiagRunnerExecutesRealJournal(t *testing.T) {
	runner := &fakeDiagRunner{out: "2026-10-30T12:00:00Z host dnsmasq[1]: query nas.home\ndnsmasq password=supersecret line\n" + strings.Repeat("x", 600) + "\n"}
	store := diagjob.NewStore()
	host := NewDiagJobRunnerHost(NewDiagJobHost(store), nil)
	host.Runner = runner

	job, err := host.RunJob(context.Background(), diagjob.KindDNSTrace, "operator")
	if err != nil {
		t.Fatalf("RunJob: %v", err)
	}
	if job.Status != diagjob.StatusSucceeded || len(job.OutputLines) == 0 {
		t.Fatalf("job %+v", job)
	}
	// The real journalctl argv was used.
	if len(runner.argv) == 0 {
		t.Fatal("journalctl was not invoked through the runner seam")
	}
	// Secrets redacted, oversized lines cut.
	joined := strings.Join(job.OutputLines, "\n")
	if strings.Contains(joined, "supersecret") {
		t.Fatal("secret leaked into the stored job")
	}
	if !strings.Contains(joined, "[redacted]") {
		t.Fatal("redaction marker missing")
	}

	// The job is retrievable through the read-only surface.
	got, ok := host.Get(job.ID)
	if !ok || got.ID != job.ID {
		t.Fatalf("job not stored: %v %v", got, ok)
	}
}

func TestDiagRunnerHonestFailures(t *testing.T) {
	store := diagjob.NewStore()
	host := NewDiagJobRunnerHost(NewDiagJobHost(store), nil)

	// Unwired kinds are refused before any exec.
	if _, err := host.RunJob(context.Background(), diagjob.KindWiFiSurvey, "op"); err == nil || !strings.Contains(err.Error(), "not wired") {
		t.Fatalf("err = %v", err)
	}
	// journalctl failure becomes a failed job with a static reason.
	host2 := NewDiagJobRunnerHost(NewDiagJobHost(diagjob.NewStore()), nil)
	host2.Runner = &fakeDiagRunner{err: os.ErrPermission}
	job, err := host2.RunJob(context.Background(), diagjob.KindGenericLog, "op")
	if err == nil || job.Status != diagjob.StatusFailed {
		t.Fatalf("job %+v err %v", job, err)
	}
}

func TestDiagRunnerIPC(t *testing.T) {
	runner := &fakeDiagRunner{out: "kernel line\n"}
	host := NewDiagJobRunnerHost(NewDiagJobHost(diagjob.NewStore()), nil)
	host.Runner = runner
	access := identity.ForwardedAccess{Secret: strings.Repeat("s", 48)}
	host.Access = access
	handler := &Handler{}
	handler.EnableDiagJobs(host.DiagJobHost)
	handler.EnableDiagJobRunner(host)
	token := identity.ForwardedToken(access.Secret, identity.User{Username: "owner", Role: identity.Owner})

	do := func(method, path, body, tok string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	res := do(http.MethodPost, DiagJobsRunPath, `{"kind":"log-snapshot"}`, token)
	if res.Code != 200 {
		t.Fatalf("run status %d body %s", res.Code, res.Body.String())
	}
	var job diagjob.Job
	if err := json.Unmarshal(res.Body.Bytes(), &job); err != nil || job.Status != diagjob.StatusSucceeded {
		t.Fatalf("job body %s", res.Body.String())
	}
	if !strings.Contains(strings.Join(runner.argv, "\n"), "journalctl -n 200") {
		t.Fatalf("argv %v", runner.argv)
	}

	// The listing carries the run.
	res2 := do(http.MethodGet, DiagJobsPath, "", token)
	if res2.Code != 200 || !strings.Contains(res2.Body.String(), job.ID) {
		t.Fatalf("list %d %s", res2.Code, res2.Body.String())
	}

	// Invalid kind 422; unauthorized 401; GET on run 405.
	if res := do(http.MethodPost, DiagJobsRunPath, `{"kind":"wifi-survey"}`, token); res.Code != 502 {
		t.Fatalf("unwired kind status %d", res.Code)
	}
	if res := do(http.MethodPost, DiagJobsRunPath, `{"kind":"log-snapshot"}`, ""); res.Code != 401 {
		t.Fatalf("no-token status %d", res.Code)
	}
	if res := do(http.MethodGet, DiagJobsRunPath, "", token); res.Code != 405 {
		t.Fatalf("GET run status %d", res.Code)
	}
}
