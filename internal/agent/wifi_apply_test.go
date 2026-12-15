// agent/wifi_apply_test.go: journal-first Wi-Fi Safe Apply contracts.
// Every test drives the real safeapply controller over a private
// journal directory and a fake hostapd boundary, so the commit,
// rollback and recovery semantics verified here are the production
// semantics.
package agent

import (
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
	"github.com/CrazyDuckLab/DuckOS/internal/wifi"
)

func newWifiApplyFixture(t *testing.T, bridges []string) (*WifiApplyService, *WifiControlHost, *wifiFakeSvc, string) {
	t.Helper()
	dir := privateTestDir(t)
	svc := &wifiFakeSvc{}
	host := NewWifiControlHost(dir, wifiFakeVault{pass: "orchestra-lamp"}, svc, WifiProber{Run: fakeIwRun()}, nil)
	host.Bridges = func() []string { return bridges }
	storeDir := filepath.Join(dir, "wifi-state")
	apply, err := NewWifiApplyService(storeDir, host, nil)
	if err != nil {
		t.Fatalf("NewWifiApplyService: %v", err)
	}
	t.Cleanup(apply.Close)
	return apply, host, svc, dir
}

func saveDraft(t *testing.T, host *WifiControlHost, aps ...wifi.AP) wifi.Topology {
	t.Helper()
	top, err := wifi.Build(aps, time.Now())
	if err != nil {
		t.Fatalf("build topology: %v", err)
	}
	if err := host.SetTopology(top); err != nil {
		t.Fatalf("save draft: %v", err)
	}
	return top
}

func waitForPhase(t *testing.T, apply *WifiApplyService, phase string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		tx, _, err := apply.Transaction()
		if err == nil && tx != nil && tx.Phase == phase {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	tx, _, _ := apply.Transaction()
	t.Fatalf("transaction never reached phase %q (now: %+v)", phase, tx)
}

// pendingTxID waits for the awaiting-confirmation phase and returns
// the durable transaction id. The submit response only carries the
// request progress; the id materialises with the journal transition.
func pendingTxID(t *testing.T, apply *WifiApplyService) string {
	t.Helper()
	waitForPhase(t, apply, "awaiting-confirmation")
	tx, _, err := apply.Transaction()
	if err != nil || tx == nil || tx.ID == "" {
		t.Fatalf("awaiting-confirmation transaction is missing an id (tx=%+v err=%v)", tx, err)
	}
	return tx.ID
}

func TestWifiApplyJournalCommitRequiresConfirm(t *testing.T) {
	apply, host, svc, _ := newWifiApplyFixture(t, []string{"br-lan"})
	saveDraft(t, host, apFor("home"))

	if _, err := apply.Apply(context.Background(), "test", "wifi apply"); err != nil {
		t.Fatalf("apply: %v", err)
	}
	txID := pendingTxID(t, apply)

	// The runtime runs the candidate while the transaction is
	// pending, and the rendered config carries the resolved LAN
	// bridge.
	if svc.state != "active" {
		t.Fatalf("unit should be active while awaiting confirmation, state=%q", svc.state)
	}
	if !strings.Contains(svc.conf, "bridge=br-lan") {
		t.Fatalf("rendered config must attach the AP to br-lan, got:\n%s", svc.conf)
	}
	if !strings.Contains(svc.conf, "ssid=duck-home") {
		t.Fatalf("rendered config must carry the planned ssid, got:\n%s", svc.conf)
	}
	if svc.conf == "" || strings.Contains(svc.conf, "orchestra-lamp") == false {
		t.Fatalf("rendered config must materialise the resolved passphrase")
	}

	if err := apply.Confirm(txID); err != nil {
		t.Fatalf("confirm: %v", err)
	}
	tx, _, err := apply.Transaction()
	if err != nil {
		t.Fatal(err)
	}
	if tx != nil {
		t.Fatalf("no transaction should be pending after confirm, got %+v", tx)
	}
	// The journaled current is the committed candidate.
	current, _, err := apply.currentDoc()
	if err != nil {
		t.Fatal(err)
	}
	committed, err := wifi.ParseTopology(current)
	if err != nil {
		t.Fatalf("journal current must parse: %v", err)
	}
	if len(committed.APs) != 1 || committed.APs[0].ID != "home" {
		t.Fatalf("journal current must be the committed plan, got %+v", committed.APs)
	}
}

func TestWifiApplyRollbackRestoresHostState(t *testing.T) {
	apply, host, svc, _ := newWifiApplyFixture(t, []string{"br-lan"})
	// Production-realistic sequence: the previous plan was committed
	// earlier (journal and host agree), then the operator applies a
	// new plan and rolls it back inside the window.
	saveDraft(t, host, apFor("old"))
	if _, err := apply.Apply(context.Background(), "test", "wifi apply"); err != nil {
		t.Fatalf("apply old: %v", err)
	}
	if err := apply.Confirm(pendingTxID(t, apply)); err != nil {
		t.Fatalf("confirm old: %v", err)
	}
	if !strings.Contains(svc.conf, "ssid=duck-old") {
		t.Fatalf("old plan should be live, got:\n%s", svc.conf)
	}
	saveDraft(t, host, apFor("home"))
	if _, err := apply.Apply(context.Background(), "test", "wifi apply"); err != nil {
		t.Fatalf("apply new: %v", err)
	}
	txID := pendingTxID(t, apply)
	if !strings.Contains(svc.conf, "ssid=duck-home") {
		t.Fatalf("candidate should be live while pending, got:\n%s", svc.conf)
	}
	if err := apply.Rollback(txID); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if !strings.Contains(svc.conf, "ssid=duck-old") {
		t.Fatalf("rollback must restore the previous config bytes byte-for-byte, got:\n%s", svc.conf)
	}
	if svc.state != "active" {
		t.Fatalf("rollback must restore the previous unit state, state=%q", svc.state)
	}
	tx, _, _ := apply.Transaction()
	if tx != nil {
		t.Fatalf("no transaction should be pending after rollback, got %+v", tx)
	}
}

// TestWifiApplyRollbackRestoresBytesOnBaselineMismatch proves the
// restore happens before the verification verdict: when the journal
// baseline does not describe the live host (pre-RC3 upgrade state),
// the rollback still replays the captured bytes and then reports the
// honest recovery-required outcome instead of pretending success.
func TestWifiApplyRollbackRestoresBytesOnBaselineMismatch(t *testing.T) {
	apply, host, svc, _ := newWifiApplyFixture(t, []string{"br-lan"})
	// Pre-RC3 reality: the journal baseline is empty but a radio is
	// live with secret-bearing config from an earlier era.
	svc.state = "active"
	svc.conf = "old-secret-config"
	svc.exists = true
	saveDraft(t, host, apFor("home"))
	if _, err := apply.Apply(context.Background(), "test", "wifi apply"); err != nil {
		t.Fatalf("apply: %v", err)
	}
	txID := pendingTxID(t, apply)
	err := apply.Rollback(txID)
	if err == nil {
		t.Fatal("rollback against a mismatched journal baseline must report the honest failure")
	}
	if svc.conf != "old-secret-config" {
		t.Fatalf("the captured bytes must still be restored, got:\n%s", svc.conf)
	}
	if svc.state != "active" {
		t.Fatalf("the captured unit state must still be restored, state=%q", svc.state)
	}
}

func TestWifiApplyRollbackStopsUnitWhenItWasStopped(t *testing.T) {
	apply, host, svc, _ := newWifiApplyFixture(t, []string{"br-lan"})
	saveDraft(t, host, apFor("home"))

	if _, err := apply.Apply(context.Background(), "test", "wifi apply"); err != nil {
		t.Fatalf("apply: %v", err)
	}
	txID := pendingTxID(t, apply)
	if err := apply.Rollback(txID); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if svc.state != "inactive" {
		t.Fatalf("rollback must restore the stopped unit, state=%q", svc.state)
	}
	if svc.exists {
		t.Fatalf("rollback must remove the rendered secret config, exists=%v", svc.exists)
	}
}

func TestWifiApplyPreflightRefusesUnknownBridge(t *testing.T) {
	apply, host, svc, _ := newWifiApplyFixture(t, []string{"br-lan"})
	ap := apFor("home")
	ap.Bridge = "br-guest"
	saveDraft(t, host, ap)

	// Admission is asynchronous: a preflight refusal surfaces as the
	// failed job phase, and the runtime stays untouched.
	if _, err := apply.Apply(context.Background(), "test", "wifi apply"); err != nil {
		t.Fatalf("admission itself must succeed: %v", err)
	}
	waitForPhase(t, apply, "failed")
	if svc.state == "active" {
		t.Fatal("runtime must stay untouched when the bridge binding fails")
	}
}

func TestWifiApplyPreflightRefusesAmbiguousBridgePlan(t *testing.T) {
	apply, host, svc, _ := newWifiApplyFixture(t, []string{"br-lan", "br-guest"})
	saveDraft(t, host, apFor("home"))

	if _, err := apply.Apply(context.Background(), "test", "wifi apply"); err != nil {
		t.Fatalf("admission itself must succeed: %v", err)
	}
	waitForPhase(t, apply, "failed")
	if svc.state == "active" {
		t.Fatal("a multi-bridge plan must require an explicit bridge before the radio moves")
	}
}

func TestWifiApplyExplicitBridgeMustExist(t *testing.T) {
	apply, host, svc, _ := newWifiApplyFixture(t, []string{"br-lan", "br-guest"})
	ap := apFor("home")
	ap.Bridge = "br-guest"
	saveDraft(t, host, ap)

	if _, err := apply.Apply(context.Background(), "test", "wifi apply"); err != nil {
		t.Fatalf("apply: %v", err)
	}
	txID := pendingTxID(t, apply)
	if !strings.Contains(svc.conf, "bridge=br-guest") {
		t.Fatalf("rendered config must attach to the explicit bridge, got:\n%s", svc.conf)
	}
	if err := apply.Confirm(txID); err != nil {
		t.Fatalf("confirm: %v", err)
	}
}

func TestWifiApplyEmptyPlanStopsUnitAndVerifyHolds(t *testing.T) {
	apply, host, svc, _ := newWifiApplyFixture(t, []string{"br-lan"})
	svc.state = "active"
	svc.conf = "stale-secret"
	svc.exists = true
	saveDraft(t, host) // empty plan

	if _, err := apply.Apply(context.Background(), "test", "wifi apply"); err != nil {
		t.Fatalf("apply: %v", err)
	}
	txID := pendingTxID(t, apply)
	if svc.exists || svc.state == "active" {
		t.Fatalf("empty plan must stop the unit and remove secret config, state=%q exists=%v", svc.state, svc.exists)
	}
	if err := apply.Confirm(txID); err != nil {
		t.Fatalf("confirm: %v", err)
	}
}

func TestWifiApplyStartupReconcileConvergesToJournal(t *testing.T) {
	apply, host, svc, _ := newWifiApplyFixture(t, []string{"br-lan"})
	// Commit a plan through the real pipeline first: the journal
	// then holds the confirmed candidate an earlier boot left.
	saveDraft(t, host, apFor("home"))
	if _, err := apply.Apply(context.Background(), "test", "wifi apply"); err != nil {
		t.Fatalf("apply: %v", err)
	}
	txID := pendingTxID(t, apply)
	if err := apply.Confirm(txID); err != nil {
		t.Fatalf("confirm: %v", err)
	}
	// Runtime drifts after a reboot (unit stopped, config gone).
	svc.state = "inactive"
	svc.conf = ""
	svc.exists = false
	if err := apply.StartupReconcile(context.Background()); err != nil {
		t.Fatalf("startup reconcile: %v", err)
	}
	if svc.state != "active" || !strings.Contains(svc.conf, "ssid=duck-home") {
		t.Fatalf("reconcile must converge to the journaled plan, state=%q conf:\n%s", svc.state, svc.conf)
	}
}

func TestWifiApplyClosedServiceRefuses(t *testing.T) {
	apply, host, _, _ := newWifiApplyFixture(t, []string{"br-lan"})
	saveDraft(t, host, apFor("home"))
	apply.Close()
	if _, err := apply.Apply(context.Background(), "test", "wifi apply"); err == nil {
		t.Fatal("a closed apply service must refuse")
	}
	if err := apply.Confirm(strings.Repeat("a", 32)); err == nil {
		t.Fatal("a closed apply service must refuse confirm")
	}
}

// TestWifiApplyIPCEndToEnd drives the agent IPC surface exactly as the
// engine proxy does: PUT topology, POST apply (202 admitted), poll
// status for the pending transaction, POST confirm, and observe the
// committed runtime — plus the reader identity refusal on the
// mutating verbs.
func TestWifiApplyIPCEndToEnd(t *testing.T) {
	dir := privateTestDir(t)
	svc := &wifiFakeSvc{}
	access := identity.ForwardedAccess{Secret: strings.Repeat("s", 48)}
	host := NewWifiControlHost(dir, wifiFakeVault{pass: "orchestra-lamp"}, svc, WifiProber{Run: fakeIwRun()}, nil)
	host.Access = access
	host.Bridges = func() []string { return []string{"br-lan"} }
	apply, err := NewWifiApplyService(filepath.Join(dir, "wifi-state"), host, access)
	if err != nil {
		t.Fatalf("NewWifiApplyService: %v", err)
	}
	t.Cleanup(apply.Close)
	h := NewHandler(nil)
	h.EnableWifi(host)
	h.EnableWifiApply(apply)

	token := identity.ForwardedToken(access.Secret, identity.User{Username: "owner", Role: identity.Owner})
	reader := identity.ForwardedToken(access.Secret, identity.User{Username: "reader", Role: identity.ReadOnly})

	do := func(method, path, tok, body string) *http.Response {
		t.Helper()
		var rd io.Reader
		if body != "" {
			rd = strings.NewReader(body)
		}
		req := httptest.NewRequest(method, path, rd)
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Result()
	}

	// Reader mutation is refused before anything moves.
	if res := do(http.MethodPost, WifiApplyPath, reader, ""); res.StatusCode != http.StatusForbidden {
		t.Fatalf("reader apply must be forbidden, got %d", res.StatusCode)
	}

	if res := do(http.MethodPut, WifiTopologyPath, token, mustDraftJSON(t, apFor("home"))); res.StatusCode != http.StatusOK {
		t.Fatalf("topology PUT failed: %d", res.StatusCode)
	}
	res := do(http.MethodPost, WifiApplyPath, token, "")
	defer res.Body.Close()
	if res.StatusCode != http.StatusAccepted {
		t.Fatalf("apply must be admitted with 202, got %d", res.StatusCode)
	}
	var admitted struct {
		Status        string `json:"status"`
		TransactionID string `json:"transactionId"`
	}
	_ = json.NewDecoder(res.Body).Decode(&admitted)
	if admitted.Status != "admitted" {
		t.Fatalf("admission body must be admitted, got %+v", admitted)
	}

	waitForPhase(t, apply, "awaiting-confirmation")
	tx, _, err := apply.Transaction()
	if err != nil || tx == nil || tx.ID == "" {
		t.Fatalf("pending transaction missing: %+v err=%v", tx, err)
	}

	// Status carries the bounded pending transaction view.
	statusRes := do(http.MethodGet, WifiPath, token, "")
	statusBody, _ := io.ReadAll(statusRes.Body)
	statusRes.Body.Close()
	var st wifi.Status
	if err := json.Unmarshal(statusBody, &st); err != nil {
		t.Fatalf("status decode: %v", err)
	}
	if st.Transaction == nil || st.Transaction.Phase != "awaiting-confirmation" {
		t.Fatalf("status must surface the pending transaction, got %+v", st.Transaction)
	}
	if len(st.Bridges) != 1 || st.Bridges[0] != "br-lan" {
		t.Fatalf("status must expose the LAN bridges, got %v", st.Bridges)
	}

	if res := do(http.MethodPost, WifiConfirmPath, token, `{"transactionId":"`+tx.ID+`"}`); res.StatusCode != http.StatusOK {
		t.Fatalf("confirm must succeed, got %d", res.StatusCode)
	}
	if svc.state != "active" || !strings.Contains(svc.conf, "bridge=br-lan") {
		t.Fatalf("confirmed runtime must run the bridged AP, state=%q", svc.state)
	}
	// Wrong-id control is refused honestly.
	if res := do(http.MethodPost, WifiRollbackPath, token, `{"transactionId":"`+strings.Repeat("0", 32)+`"}`); res.StatusCode != http.StatusConflict {
		t.Fatalf("rollback with a foreign id must conflict, got %d", res.StatusCode)
	}
}

func mustDraftJSON(t *testing.T, ap wifi.AP) string {
	t.Helper()
	top, err := wifi.Build([]wifi.AP{ap}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	raw, err := wifi.EncodeTopology(top)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
