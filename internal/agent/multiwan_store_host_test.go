package agent

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/identity"
	"github.com/CrazyDuckLab/DuckOS/internal/multiwan"
)

func multiwanStoreTopology(t *testing.T) multiwan.Topology {
	t.Helper()
	top, err := multiwan.Build([]multiwan.Group{{
		ID:       "wan-group",
		Name:     "primary",
		Strategy: multiwan.StrategyActiveBackup,
		Primary:  "wan-1",
		Interval: time.Second,
		Table:    10101,
		Members: []multiwan.Member{
			{ID: "wan-1", InterfaceID: "wan-a", Gateway: "192.0.2.1", Weight: 10},
			{ID: "wan-2", InterfaceID: "wan-b", Weight: 5},
		},
		Probes: []multiwan.Probe{
			{Target: "192.0.2.10", Member: "wan-1", Method: multiwan.HealthMethodICMP, Timeout: time.Second},
			{Target: "192.0.2.10", Member: "wan-2", Method: multiwan.HealthMethodICMP, Timeout: time.Second},
		},
	}}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return top
}

func TestMultiWANStoreRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "topology.json")
	s := NewMultiWANStore(path)
	if _, err := s.Load(); err != nil {
		t.Fatalf("missing file loads empty: %v", err)
	}
	top := multiwanStoreTopology(t)
	if err := s.Save(top); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("store file must be 0600: %v %v", info, err)
	}
	got, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Groups) != 1 || got.Groups[0].Members[0].Gateway != "192.0.2.1" {
		t.Fatalf("round trip lost data: %+v", got)
	}
}

func TestUnifiedMultiWANUnavailableMutationBoundary(t *testing.T) {
	host, err := NewMultiWANHost(multiwanStoreTopology(t))
	if err != nil {
		t.Fatal(err)
	}
	host.Access = &multiGrantAccess{grants: map[identity.Permission]bool{identity.ConfigureNetwork: true}}
	host.SetReadOnlyReason("multiwan_route_launcher_and_safe_apply_required")
	h := NewHandler(&fakeObserver{})
	h.EnableMultiWAN(host)
	get := httptest.NewRecorder()
	h.ServeMultiWAN(get, httptest.NewRequest(http.MethodGet, MultiWANPath, nil))
	if get.Code != 200 || !strings.Contains(get.Body.String(), `"configurationAvailable":false`) {
		t.Fatalf("unavailable boundary concealed: %d %s", get.Code, get.Body.String())
	}
	put := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, MultiWANPath, strings.NewReader(`{}`))
	req.Header.Set("Authorization", "Bearer synthetic-test")
	h.ServeMultiWAN(put, req)
	if put.Code != 501 {
		t.Fatalf("unqualified network mutation admitted: %d", put.Code)
	}
}

func TestMultiWANStoreRefusesGarbage(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{
		"bad.json":     `{"version":2}`,
		"unknown.json": `{"version":1,"topology":{"schemaVersion":"1","groups":[],"surprise":1}}`,
		"invalid.json": `{"version":1,"topology":{"schemaVersion":"1","groups":[{"id":"UPPER","name":"x","strategy":"active-backup","members":[{"id":"a","interfaceId":"w"}]}]}}`,
	} {
		s := NewMultiWANStore(filepath.Join(dir, name))
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Load(); err == nil {
			t.Fatalf("%s must be refused", name)
		}
	}
}

// fakeApplier records applications and can fail.
type fakeApplier struct {
	mu     sync.Mutex
	calls  []string
	failOn string
}

func (f *fakeApplier) Apply(ctx context.Context, g multiwan.Group, sel multiwan.Selection) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, g.ID+"="+sel.MemberID)
	if f.failOn == sel.MemberID {
		return errors.New("injected apply failure")
	}
	return nil
}

func TestMultiWANHostMonitorAppliesSelectionChanges(t *testing.T) {
	top := multiwanStoreTopology(t)
	host, err := NewMultiWANHost(top)
	if err != nil {
		t.Fatal(err)
	}
	applier := &fakeApplier{}
	if err := host.AttachApplier(applier); err != nil {
		t.Fatal(err)
	}
	// A runner whose primary probe fails from call 2 on: the seed
	// success keeps the primary selected, the 3rd consecutive
	// failure trips the threshold and the backup takes over.
	// The monitor's round cadence is the group interval, so the
	// test topology must use the minimum interval for the rounds
	// to fit the wait window.
	runner := &scriptedMultiwanRunner{primaryOK: []bool{true, false, false, false, false}}
	if err := host.StartMonitoring(context.Background(), runner); err != nil {
		t.Fatal(err)
	}
	// Threshold configuration after Start is atomic in the monitor:
	// the race detector must stay silent and the next round uses the
	// new values.
	host.monitor.SetHysteresis(3, 1)
	if host.monitor == nil {
		t.Fatal("monitor must be wired")
	}
	if err := host.StartMonitoring(context.Background(), runner); err == nil {
		t.Fatal("double monitor start must be refused")
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		applier.mu.Lock()
		n := len(applier.calls)
		applier.mu.Unlock()
		if n >= 2 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	applier.mu.Lock()
	defer applier.mu.Unlock()
	if len(applier.calls) < 2 {
		t.Fatalf("applier must observe the seed and the failover, got %v", applier.calls)
	}
	if !strings.Contains(applier.calls[len(applier.calls)-1], "wan-2") {
		t.Fatalf("last apply must select the backup, got %v", applier.calls)
	}
}

// scriptedMultiwanRunner returns OK for the backup probe always and
// follows the script for the primary probe (per-target counters).
type scriptedMultiwanRunner struct {
	mu        sync.Mutex
	primaryOK []bool
	calls     int
}

func (r *scriptedMultiwanRunner) Probe(ctx interface{ Done() <-chan struct{} }, p multiwan.Probe) multiwan.ProbeResult {
	r.mu.Lock()
	defer r.mu.Unlock()
	ok := true
	if p.Member == "wan-1" {
		ok = r.primaryOK[r.calls%len(r.primaryOK)]
	}
	if p.Member == "wan-1" {
		r.calls++
	}
	return multiwan.ProbeResult{Target: p.Target, Member: p.Member, Method: p.Method, OK: ok, At: time.Now()}
}

func TestMultiWANStartMonitoringRequiresRunner(t *testing.T) {
	top := multiwanStoreTopology(t)
	host, err := NewMultiWANHost(top)
	if err != nil {
		t.Fatal(err)
	}
	if err := host.StartMonitoring(context.Background(), nil); err == nil {
		t.Fatal("nil runner must be refused")
	}
}

func TestServeMultiWANPutAuthorization(t *testing.T) {
	top := multiwanStoreTopology(t)
	host, err := NewMultiWANHost(top)
	if err != nil {
		t.Fatal(err)
	}
	store := NewMultiWANStore(filepath.Join(t.TempDir(), "topology.json"))
	if err := host.AttachStore(store); err != nil {
		t.Fatal(err)
	}
	h := NewHandler(&fakeObserver{})
	h.EnableMultiWAN(host)

	body := `{"version":1,"topology":{"schemaVersion":"1","groups":[{"id":"wan-group","name":"primary","strategy":"active-backup","primary":"wan-1","interval":10000000000,"table":10100,"members":[{"id":"wan-1","interfaceId":"wan-a","weight":10},{"id":"wan-2","interfaceId":"wan-b","weight":5}],"probes":[{"target":"192.0.2.10","member":"wan-1","method":"icmp","timeout":1000000000},{"target":"192.0.2.10","member":"wan-2","method":"icmp","timeout":1000000000}]}]}}`

	// Without an Access surface the mutation is unavailable.
	req := httptest.NewRequest(http.MethodPut, "/agent/v1/multiwan", strings.NewReader(body))
	rec := httptest.NewRecorder()
	h.ServeMultiWAN(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("PUT without Access must be unavailable, got %d", rec.Code)
	}

	host.Access = &fakeUPnPAccess{grant: identity.Observe}
	req = httptest.NewRequest(http.MethodPut, "/agent/v1/multiwan", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer denied")
	rec = httptest.NewRecorder()
	h.ServeMultiWAN(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("denied token must be forbidden, got %d", rec.Code)
	}

	host.Access = &fakeUPnPAccess{grant: identity.ConfigureNetwork}
	req = httptest.NewRequest(http.MethodPut, "/agent/v1/multiwan", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer ok")
	rec = httptest.NewRecorder()
	h.ServeMultiWAN(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("authorized PUT must succeed, got %d: %s", rec.Code, rec.Body.String())
	}
	persisted, err := store.Load()
	if err != nil || len(persisted.Groups) != 1 {
		t.Fatalf("authorized PUT must persist: %v %+v", err, persisted)
	}

	// Invalid topology is a 422, not a 5xx: a non-address gateway
	// fails member validation.
	bad := strings.Replace(body, `"id":"wan-1","interfaceId":"wan-a","weight":10`, `"id":"wan-1","interfaceId":"wan-a","gateway":"not-an-address","weight":10`, 1)
	req = httptest.NewRequest(http.MethodPut, "/agent/v1/multiwan", strings.NewReader(bad))
	req.Header.Set("Authorization", "Bearer ok")
	rec = httptest.NewRecorder()
	h.ServeMultiWAN(rec, req)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid topology must be 422, got %d", rec.Code)
	}
}
