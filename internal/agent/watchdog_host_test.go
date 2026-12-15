package agent

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/identity"
	"github.com/CrazyDuckLab/DuckOS/internal/watchdog"
)

func intNano(sec int64) time.Duration { return time.Duration(sec) * time.Second }

type fakeWatchTarget struct {
	name    string
	failing bool
}

func (f fakeWatchTarget) Name() string { return f.name }
func (f fakeWatchTarget) Check(ctx context.Context) error {
	if f.failing {
		return errFakeTargetDown
	}
	return nil
}

type errFakeTargetDownType struct{}

func (errFakeTargetDownType) Error() string { return "down" }

var errFakeTargetDown = errFakeTargetDownType{}

func TestWatchdogHostIPC(t *testing.T) {
	wd := watchdog.New(watchdog.Policy{}, 15*intNano(1), fakeWatchTarget{name: "alpha"}, fakeWatchTarget{name: "beta", failing: true})
	host := NewWatchdogHost(wd, &multiGrantAccess{grants: map[identity.Permission]bool{identity.Observe: true, identity.ConfigureNetwork: true}})
	h := NewHandler(&fakeObserver{})
	h.EnableWatchdog(host)

	req := httptest.NewRequest(http.MethodGet, WatchdogPath, nil)
	req.Header.Set("Authorization", "Bearer ok")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("watchdog GET failed: %d", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"safeMode":false`) || !strings.Contains(body, `"name":"beta"`) {
		t.Fatalf("report wrong: %s", body)
	}

	// Safe-mode exit is the explicit operator action.
	req = httptest.NewRequest(http.MethodPost, WatchdogPath+"/safe-mode/exit", nil)
	req.Header.Set("Authorization", "Bearer ok")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("safe-mode exit failed: %d %s", rec.Code, rec.Body.String())
	}

	// Without the identity surface the watchdog refuses.
	host2 := NewWatchdogHost(wd, nil)
	h2 := NewHandler(&fakeObserver{})
	h2.EnableWatchdog(host2)
	req = httptest.NewRequest(http.MethodGet, WatchdogPath, nil)
	rec = httptest.NewRecorder()
	h2.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("missing Access must be 503, got %d", rec.Code)
	}
}

// TestDiskTargetObservesRealStateDir lives in
// watchdog_disk_linux_test.go: real free-space observation (statfs)
// exists only on Linux.

func TestLeaseFileTarget(t *testing.T) {
	l := LeaseFileTarget{path: "/nonexistent-lease-file"}
	if err := l.Check(context.Background()); err == nil {
		t.Fatal("missing lease file must fail")
	}
}
