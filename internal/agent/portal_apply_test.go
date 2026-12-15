//go:build linux

// portal_apply_test.go: journal-first portal configuration
// contracts over the real safeapply controller.
package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/identity"
	"github.com/CrazyDuckLab/DuckOS/internal/portal"
)

func portalConfigFixture(enabled bool) portal.Config {
	return portal.Config{
		SchemaVersion: portal.SchemaVersion, Enabled: enabled,
		InterfaceID: "lan0", InterfaceName: "lan0",
		PortalPort: 8085, SessionTTL: "1h", MaxSessions: 64,
		WalledGarden: []string{"192.0.2.0/24"},
	}
}

func newPortalApplyFixture(t *testing.T) (*PortalApplyService, *PortalHost, *fakePortalNFT, string) {
	t.Helper()
	dir := privateTestDir(t)
	nft := &fakePortalNFT{}
	host, err := OpenPortalHost(filepath.Join(dir, "portal"), nft, nil)
	if err != nil {
		t.Fatalf("portal host: %v", err)
	}
	svc, err := NewPortalApplyService(filepath.Join(dir, "portal-state"), host, nil)
	if err != nil {
		t.Fatalf("portal apply: %v", err)
	}
	t.Cleanup(svc.Close)
	return svc, host, nft, dir
}

func waitForPortalPhase(t *testing.T, svc *PortalApplyService, phase string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		id, ph, _, err := svc.Transaction()
		if err == nil && id != "" && ph == phase {
			return
		}
		if err == nil && id == "" && ph == phase {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("transaction never reached %q", phase)
}

func TestPortalConfigureTransactionCommitsAfterConfirm(t *testing.T) {
	svc, host, _, _ := newPortalApplyFixture(t)
	raw, _ := json.Marshal(portalConfigFixture(true))
	job, err := svc.Apply(context.Background(), raw, "test", "portal enable")
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	waitForPortalPhase(t, svc, "awaiting-confirmation")
	// While pending, the program must have been applied (the fake
	// records programs; the readback observes the recorded table).
	if len(host.nft.(*fakePortalNFT).programs) == 0 {
		t.Fatal("the program must be applied while awaiting confirmation")
	}
	if err := svc.Confirm(pendingPortalID(t, svc, job.TransactionID)); err != nil {
		t.Fatalf("confirm: %v", err)
	}
	cfg, existed, err := host.ReadConfigJSON()
	if err != nil || !existed || !strings.Contains(string(cfg), `"enabled":true`) {
		t.Fatalf("committed config must be durable: %s (%v)", cfg, err)
	}
}

func TestPortalConfigureRollbackRestoresCapturedConfig(t *testing.T) {
	svc, host, _, _ := newPortalApplyFixture(t)
	// Commit an enabled baseline first so journal and host agree.
	base, _ := json.Marshal(portalConfigFixture(true))
	if _, err := svc.Apply(context.Background(), base, "test", "enable"); err != nil {
		t.Fatalf("apply base: %v", err)
	}
	waitForPortalPhase(t, svc, "awaiting-confirmation")
	if err := svc.Confirm(pendingPortalID(t, svc, "")); err != nil {
		t.Fatalf("confirm base: %v", err)
	}
	// Now disable and roll back: the captured enabled config must
	// come back and the program must re-apply.
	disabled, _ := json.Marshal(portalConfigFixture(false))
	job, err := svc.Apply(context.Background(), disabled, "test", "disable")
	if err != nil {
		t.Fatalf("apply disable: %v", err)
	}
	waitForPortalPhase(t, svc, "awaiting-confirmation")
	if err := svc.Rollback(pendingPortalID(t, svc, job.TransactionID)); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	cfg, _, err := host.ReadConfigJSON()
	if err != nil || !strings.Contains(string(cfg), `"enabled":true`) {
		t.Fatalf("rollback must restore the captured config: %s (%v)", cfg, err)
	}
}

func TestPortalConfigureIPCEndToEnd(t *testing.T) {
	dir := privateTestDir(t)
	nft := &fakePortalNFT{}
	host, err := OpenPortalHost(filepath.Join(dir, "portal"), nft, nil)
	if err != nil {
		t.Fatal(err)
	}
	access := identity.ForwardedAccess{Secret: strings.Repeat("s", 48)}
	svc, err := NewPortalApplyService(filepath.Join(dir, "portal-state"), host, access)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(svc.Close)
	h := NewHandler(nil)
	h.EnablePortalApply(svc)
	token := identity.ForwardedToken(access.Secret, identity.User{Username: "owner", Role: identity.Owner})

	req := httptest.NewRequest(http.MethodPost, PortalConfigurePath, bytes.NewReader(mustJSON(t, portalConfigFixture(true))))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	res := rec.Result()
	defer res.Body.Close()
	if res.StatusCode != http.StatusAccepted {
		t.Fatalf("configure must be admitted with 202, got %d: %s", res.StatusCode, rec.Body.String())
	}
	// Reader identity is refused before anything moves.
	reader := identity.ForwardedToken(access.Secret, identity.User{Username: "reader", Role: identity.ReadOnly})
	req2 := httptest.NewRequest(http.MethodPost, PortalConfigurePath, bytes.NewReader(mustJSON(t, portalConfigFixture(true))))
	req2.Header.Set("Authorization", "Bearer "+reader)
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusForbidden {
		t.Fatalf("reader must be forbidden, got %d", rec2.Code)
	}
}

func pendingPortalID(t *testing.T, svc *PortalApplyService, fallback string) string {
	t.Helper()
	id, phase, _, err := svc.Transaction()
	if err == nil && id != "" {
		return id
	}
	if fallback != "" && phase == "awaiting-confirmation" {
		return fallback
	}
	t.Fatalf("pending transaction missing (phase=%q err=%v)", phase, err)
	return ""
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

var _ io.Reader
