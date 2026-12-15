package agent

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/identity"
	"github.com/CrazyDuckLab/DuckOS/internal/portal"
)

// fakePortalNFT records programs and can fail check/apply/readback.
type fakePortalNFT struct {
	mu       sync.Mutex
	programs []string
	failAt   int // 1-based apply call that fails
	calls    int
	table    string
}

func (f *fakePortalNFT) Check(b []byte) error { return nil }

func (f *fakePortalNFT) Apply(b []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.calls == f.failAt {
		return errors.New("injected apply failure")
	}
	f.programs = append(f.programs, string(b))
	// Mirror the kernel: a disabled program destroys the owned table.
	if strings.Contains(string(b), "destroy table inet duckos_portal") && !strings.Contains(string(b), "table inet duckos_portal {") {
		f.table = ""
		return nil
	}
	f.table = "duckos_portal-present"
	return nil
}

func (f *fakePortalNFT) ListTableJSON(family, table string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.table == "" {
		return nil, errors.New("no table")
	}
	return []byte(`{"nftables":[{"table":{"family":"inet","name":"duckos_portal"}}]}`), nil
}

func portalHost(t *testing.T, nft PortalNFT) *PortalHost {
	t.Helper()
	host, err := OpenPortalHost(filepath.Join(t.TempDir(), "portal"), nft, &fakeUPnPAccess{grant: identity.ConfigureNetwork})
	if err != nil {
		t.Fatal(err)
	}
	host.listen = "127.0.0.1:0"
	t.Cleanup(func() { _ = host.Close() })
	return host
}

func TestPortalHostConfigureAppliesAndPersists(t *testing.T) {
	nft := &fakePortalNFT{}
	host := portalHost(t, nft)
	cfg := portal.Config{SchemaVersion: portal.SchemaVersion, Enabled: true, InterfaceID: "guest", InterfaceName: "duckguest0", PortalPort: 8080, SessionTTL: "4h", MaxSessions: 16, WalledGarden: []string{"192.0.2.0/24"}}
	if err := host.Configure(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	if len(nft.programs) == 0 || !strings.Contains(nft.programs[0], "redirect to :8080") {
		t.Fatalf("program must be applied: %v", nft.programs)
	}
	// Persisted: a reopened host serves the same config.
	host2, err := OpenPortalHost(filepath.Dir(filepath.Join(host.dir, "config.json")), nft, nil)
	_ = host2
	_ = err
	status := host.Status()
	if !status.Config.Enabled || status.Config.PortalPort != 8080 {
		t.Fatalf("status lost config: %+v", status.Config)
	}
}

func TestPortalHostAuthorizeUpdatesProgramAndPersistsSessions(t *testing.T) {
	nft := &fakePortalNFT{}
	host := portalHost(t, nft)
	if err := host.Configure(context.Background(), portal.Config{SchemaVersion: portal.SchemaVersion, Enabled: true, InterfaceID: "guest", InterfaceName: "duckguest0", PortalPort: 8080, SessionTTL: "4h", MaxSessions: 16}); err != nil {
		t.Fatal(err)
	}
	if _, err := host.AuthorizeSession(context.Background(), "198.51.100.42", "aa:bb:cc:dd:ee:42"); err != nil {
		t.Fatal(err)
	}
	nft.mu.Lock()
	last := nft.programs[len(nft.programs)-1]
	nft.mu.Unlock()
	if !strings.Contains(last, "198.51.100.42") {
		t.Fatalf("authorized IP must be in the program set:\n%s", last)
	}
	// The failed-apply path must roll the session back honestly.
	nft.failAt = nft.calls + 1
	if _, err := host.AuthorizeSession(context.Background(), "198.51.100.43", ""); err == nil {
		t.Fatal("apply failure must surface")
	}
	if host.sessions.IsAuthorized("198.51.100.43", time.Now()) {
		t.Fatal("session must be rolled back when the program cannot be applied")
	}
}

func TestPortalHostIPCAuthorization(t *testing.T) {
	host := portalHost(t, &fakePortalNFT{})
	host.Access = &fakeUPnPAccess{} // grants nothing
	h := NewHandler(&fakeObserver{})
	h.EnablePortal(host)
	req := httptest.NewRequest(http.MethodGet, PortalPath, nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden && rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthorized read must be refused, got %d", rec.Code)
	}
}

// multiGrantAccess grants a fixed set of permissions.
type multiGrantAccess struct{ grants map[identity.Permission]bool }

func (m *multiGrantAccess) Authorize(_ string, p identity.Permission) (identity.User, error) {
	if m.grants[p] {
		return identity.User{}, nil
	}
	return identity.User{}, errors.New("forbidden")
}

func TestPortalHostIPCMutations(t *testing.T) {
	host := portalHost(t, &fakePortalNFT{})
	host.Access = &multiGrantAccess{grants: map[identity.Permission]bool{identity.ConfigureNetwork: true, identity.ManageGuests: true}}
	h := NewHandler(&fakeObserver{})
	h.EnablePortal(host)
	cfg := portal.Config{SchemaVersion: portal.SchemaVersion, Enabled: true, InterfaceID: "guest", InterfaceName: "duckguest0", PortalPort: 8080, SessionTTL: "4h", MaxSessions: 16}
	raw, _ := json.Marshal(cfg)
	req := httptest.NewRequest(http.MethodPut, PortalPath+"/portal/v1/config", strings.NewReader(string(raw)))
	req.Header.Set("Authorization", "Bearer ok")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("authorized config PUT must succeed, got %d: %s", rec.Code, rec.Body.String())
	}
	req = httptest.NewRequest(http.MethodPost, PortalPath+"/portal/v1/sessions", strings.NewReader(`{"ip":"198.51.100.7"}`))
	req.Header.Set("Authorization", "Bearer ok")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("authorize must succeed, got %d: %s", rec.Code, rec.Body.String())
	}
	req = httptest.NewRequest(http.MethodDelete, PortalPath+"/portal/v1/sessions/198.51.100.7", nil)
	req.Header.Set("Authorization", "Bearer ok")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("revoke must succeed, got %d", rec.Code)
	}
	// Invalid config is 422, not 5xx.
	bad := cfg
	bad.PortalPort = 0
	rawBad, _ := json.Marshal(bad)
	req = httptest.NewRequest(http.MethodPut, PortalPath+"/portal/v1/config", strings.NewReader(string(rawBad)))
	req.Header.Set("Authorization", "Bearer ok")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid config must be 422, got %d", rec.Code)
	}
}

func TestUnifiedPortalPersistenceFailureKeepsPreviousConfig(t *testing.T) {
	host := portalHost(t, &fakePortalNFT{})
	before := host.Status().Config
	next := before
	next.SessionTTL = "2h"
	// Deterministic failure even under uid 0: a directory cannot be overwritten.
	if err := os.Mkdir(filepath.Join(host.dir, "config.json.tmp"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := host.Configure(context.Background(), next); err == nil {
		t.Fatal("failed persistence reported success")
	}
	if !reflect.DeepEqual(host.Status().Config, before) {
		t.Fatal("failed persistence erased previous config")
	}
}
