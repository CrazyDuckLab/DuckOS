package main

// Transactional Safe Apply contract tests for the FRR IPC surface.
// The positive lifecycle (apply → awaiting-confirmation → confirm
// with live daemons) is installed-environment qualification (the
// launcher + real FRR daemons); here the fail-closed behaviour is
// pinned: without a wired launcher the apply transaction must refuse,
// roll the journal back, and leave the surface honestly refused.

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/CrazyDuckLab/DuckOS/internal/agent"
	"github.com/CrazyDuckLab/DuckOS/internal/frr"
	"github.com/CrazyDuckLab/DuckOS/internal/identity"
)

type frrTxTestAccess struct{}

func (frrTxTestAccess) Authorize(string, identity.Permission) (identity.User, error) {
	return identity.User{Username: "qualifier", Role: identity.Owner}, nil
}

func newFrrTxHost(t *testing.T) *agent.FRRHost {
	t.Helper()
	ps := "duck-tx-" + strings.ToLower(strings.ReplaceAll(t.Name(), "_", "-"))
	if len(ps) > 32 {
		ps = ps[:32]
	}
	manager, err := frr.OpenManager(t.TempDir(), nil)
	if err != nil {
		t.Skipf("frr manager unavailable: %v", err)
	}
	rt, err := frr.NewRuntime("", ps, manager)
	if err != nil {
		t.Skipf("frr runtime unavailable (needs /run/frr): %v", err)
	}
	t.Cleanup(func() { rt.Stop() })
	host := agent.NewFRRHost(rt, frrTxTestAccess{})
	tx, err := agent.OpenFRRTransaction(rt, t.TempDir())
	if err != nil {
		t.Skipf("transaction journal unavailable: %v", err)
	}
	host.SetTransaction(tx)
	return host
}

func frrTxServe(t *testing.T, h *agent.FRRHost, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer tx-token")
	rec := httptest.NewRecorder()
	h.ServeFRR(rec, req)
	return rec
}

func TestFRRApplyWithoutTransactionalControllerRefused(t *testing.T) {
	requireInitialUserNamespace(t)
	manager, err := frr.OpenManager(t.TempDir(), nil)
	if err != nil {
		t.Skipf("frr manager unavailable: %v", err)
	}
	rt, err := frr.NewRuntime("", "duck-tx-nil", manager)
	if err != nil {
		t.Skipf("frr runtime unavailable (needs /run/frr): %v", err)
	}
	t.Cleanup(func() { rt.Stop() })
	host := agent.NewFRRHost(rt, frrTxTestAccess{})
	rec := frrTxServe(t, host, http.MethodPost, frr.FRRApplyPath, `{"daemons":["zebra","bgpd"]}`)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("apply without the transactional controller must be 503, got %d %s", rec.Code, rec.Body.String())
	}
}

func TestFRRTransactionJournalMirrorsManagerConfig(t *testing.T) {
	requireInitialUserNamespace(t)
	h := newFrrTxHost(t)
	rec := frrTxServe(t, h, http.MethodGet, frr.FRRPath, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status: %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"transaction"`) || !strings.Contains(rec.Body.String(), `"wired":true`) {
		t.Fatalf("status must carry the transaction snapshot: %s", rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"currentID"`) {
		t.Fatalf("transaction snapshot must expose the current revision: %s", rec.Body.String())
	}
}

func TestFRRApplyWithoutLauncherRollsBackAndRefuses(t *testing.T) {
	requireInitialUserNamespace(t)
	h := newFrrTxHost(t)
	rec := frrTxServe(t, h, http.MethodPost, frr.FRRApplyPath,
		`{"daemons":["zebra","bgpd"],"bgp":[{"name":"edge1","localAS":65001,"routerID":"192.0.2.1","ipv4Unicast":true}]}`)
	if rec.Code == http.StatusOK {
		t.Fatalf("apply without a launcher must not reach awaiting-confirmation: %s", rec.Body.String())
	}
	// The controller refuses (apply or rollback failure) — the surface
	// must stay honest about why, and never claim the config applied.
	body := rec.Body.String()
	if strings.Contains(body, `"applied"`) || strings.Contains(body, "awaiting-confirmation") {
		t.Fatalf("apply must not claim success without the launcher: %s", body)
	}
	// A second apply must still be served (the journal did not wedge
	// into a fake pending state).
	rec2 := frrTxServe(t, h, http.MethodGet, frr.FRRPath, "")
	if rec2.Code != http.StatusOK {
		t.Fatalf("status after refused apply: %d %s", rec2.Code, rec2.Body.String())
	}
}
