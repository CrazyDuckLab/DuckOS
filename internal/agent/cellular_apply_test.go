// agent/cellular_apply_test.go: journal-first cellular intent
// contracts over the real safeapply controller and a scripted mmcli.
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

	"github.com/CrazyDuckLab/DuckOS/internal/cellular"
	"github.com/CrazyDuckLab/DuckOS/internal/identity"
)

// statefulMM tracks a connect/disconnect lifecycle across calls so the
// journal adapter's Capture/Apply/Verify/Restore sequence observes
// honest state transitions.
type statefulMM struct {
	scriptableMM
	connected bool
}

func (s *statefulMM) Run(ctx context.Context, args ...string) ([]byte, error) {
	joined := strings.Join(args, " ")
	switch {
	case joined == "-m 0 --simple-connect apn=internet,ip-type=ipv4v6,allow-roaming=false":
		s.connected = true
	case joined == "-m 0 --simple-disconnect":
		s.connected = false
	}
	if joined == "-m 0" {
		if s.connected {
			return []byte(mmStatusReady), nil
		}
		return []byte(mmStatusRegistered), nil
	}
	if strings.HasPrefix(joined, "-b ") {
		if !s.connected {
			return []byte("Bearer '0'\n  connected: no\n"), nil
		}
		return []byte(mmBearerConnected), nil
	}
	return s.scriptableMM.Run(ctx, args...)
}

const mmBearerConnected = `
Bearer '0'
  -------------------------
  Status         |   connected: yes
                 |   interface: wwan0
  -------------------------
  Properties     |   apn: internet
  -------------------------
  IPv4           |   address: 10.117.22.51
                 |   gateway: 10.117.22.52
                 |   dns: 10.117.8.1, 10.117.8.2
  -------------------------
`

func newCellularFixture(t *testing.T) (*CellularApplyService, *ModemControl, *statefulMM, string) {
	t.Helper()
	dir := privateTestDir(t)
	mm := &statefulMM{scriptableMM: scriptableMM{
		responses: map[string][]byte{
			"-L --output-json":   modemInventoryJSON("0"),
			"-m 0 --output-json": []byte(mmDetailJSON),
		},
	}}
	control := NewModemControl(dir, mm)
	control.RequireSafeApply = true
	planFixture(t, dir, cellular.AuthNone)
	svc, err := NewCellularApplyService(filepath.Join(dir, "cellular-state"), control, nil)
	if err != nil {
		t.Fatalf("NewCellularApplyService: %v", err)
	}
	t.Cleanup(svc.Close)
	return svc, control, mm, dir
}

func confirmCellularTx(t *testing.T, svc *CellularApplyService) {
	t.Helper()
	waitForCellularPhase(t, svc, "awaiting-confirmation")
	tx, _, err := svc.Transaction()
	if err != nil || tx == nil || tx.ID == "" {
		t.Fatalf("pending intent missing: %v", err)
	}
	if err := svc.Confirm(tx.ID); err != nil {
		t.Fatalf("confirm: %v", err)
	}
}

func waitForCellularPhase(t *testing.T, svc *CellularApplyService, phase string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		tx, _, err := svc.Transaction()
		if err == nil && tx != nil && tx.Phase == phase {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	tx, _, _ := svc.Transaction()
	t.Fatalf("transaction never reached phase %q (now: %+v)", phase, tx)
}

func TestCellularConnectIntentCommitsAfterConfirm(t *testing.T) {
	svc, control, mm, _ := newCellularFixture(t)
	mm.connected = false

	if _, err := svc.Apply(context.Background(), cellular.Intent{SchemaVersion: cellular.SchemaVersion, Desired: cellular.IntentConnected, Profile: "main"}, "test", "connect"); err != nil {
		t.Fatalf("apply: %v", err)
	}
	waitForCellularPhase(t, svc, "awaiting-confirmation")
	// While pending the bearer is up; verification demanded the
	// interface and the readback proved it.
	if !mm.connected {
		t.Fatal("bearer must be live while awaiting confirmation")
	}
	st, err := control.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if st.Interface != "wwan0" || !st.Bearer.Connected {
		t.Fatalf("bearer readback must prove wwan0 connectivity, got iface=%q bearer=%+v", st.Interface, st.Bearer)
	}
	if len(st.Bearer.IPv4) != 1 || st.Bearer.IPv4[0] != "10.117.22.51" {
		t.Fatalf("bearer IPv4 readback must be typed, got %v", st.Bearer.IPv4)
	}
	if st.Bearer.Gateway != "10.117.22.52" || len(st.Bearer.DNS) != 2 {
		t.Fatalf("bearer gateway/dns readback must be typed, got %+v", st.Bearer)
	}
	confirmCellularTx(t, svc)
	desired, err := svc.DesiredIntent()
	if err != nil {
		t.Fatal(err)
	}
	if desired.Desired != cellular.IntentConnected || desired.Profile != "main" {
		t.Fatalf("committed intent must be durable, got %+v", desired)
	}
}

func TestCellularDisconnectIntentIsDurable(t *testing.T) {
	svc, control, mm, _ := newCellularFixture(t)
	mm.connected = true

	// Commit a connected baseline first: a no-op disconnect against
	// the disconnected journal baseline is refused as no-change.
	if _, err := svc.Apply(context.Background(), cellular.Intent{SchemaVersion: cellular.SchemaVersion, Desired: cellular.IntentConnected}, "test", "connect"); err != nil {
		t.Fatalf("apply: %v", err)
	}
	confirmCellularTx(t, svc)
	if _, err := svc.Apply(context.Background(), cellular.Intent{SchemaVersion: cellular.SchemaVersion, Desired: cellular.IntentDisconnected}, "test", "disconnect"); err != nil {
		t.Fatalf("apply disconnect: %v", err)
	}
	confirmCellularTx(t, svc)
	desired, err := svc.DesiredIntent()
	if err != nil {
		t.Fatal(err)
	}
	if desired.Desired != cellular.IntentDisconnected {
		t.Fatalf("the disconnect intent must survive, got %+v", desired)
	}
	// The reconciler keeps the bearer down: even with a connected
	// modem it tears the bearer back and converges to the intent.
	mm.connected = true
	if _, err := control.ReconcileIntent(context.Background(), &desired); err != nil {
		t.Fatalf("reconcile disconnected intent: %v", err)
	}
	if mm.connected {
		t.Fatal("reconciler must keep a committed disconnect down")
	}
}

func TestCellularReconcilerConnectsCommittedIntent(t *testing.T) {
	svc, control, mm, _ := newCellularFixture(t)
	mm.connected = false
	intent := cellular.Intent{SchemaVersion: cellular.SchemaVersion, Desired: cellular.IntentConnected, Profile: "main"}
	// Seed the journal by committing the intent through the pipeline.
	if _, err := svc.Apply(context.Background(), intent, "test", "connect"); err != nil {
		t.Fatalf("apply: %v", err)
	}
	confirmCellularTx(t, svc)
	mm.connected = false
	st, err := control.ReconcileIntent(context.Background(), &intent)
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if !mm.connected {
		t.Fatal("reconciler must restore a committed connect intent")
	}
	if st.State != cellular.StateConnected {
		t.Fatalf("reconcile status must be connected, got %q", st.State)
	}
}

func TestCellularPreflightRefusesCredentialProfiles(t *testing.T) {
	dir := privateTestDir(t)
	mm := &statefulMM{scriptableMM: scriptableMM{
		responses: map[string][]byte{
			"-L --output-json":   modemInventoryJSON("0"),
			"-m 0 --output-json": []byte(mmDetailJSON),
		},
	}}
	control := NewModemControl(dir, mm)
	control.RequireSafeApply = true
	planFixture(t, dir, cellular.AuthCHAP)
	svc, err := NewCellularApplyService(filepath.Join(dir, "cellular-state"), control, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(svc.Close)
	if _, err := svc.Apply(context.Background(), cellular.Intent{SchemaVersion: cellular.SchemaVersion, Desired: cellular.IntentConnected, Profile: "main"}, "test", "connect"); err != nil {
		t.Fatalf("admission: %v", err)
	}
	waitForCellularPhase(t, svc, "failed")
	if mm.connected {
		t.Fatal("a credential-bearing profile must never reach the modem")
	}
}

func TestCellularRollbackRestoresConnectionState(t *testing.T) {
	svc, control, mm, _ := newCellularFixture(t)
	mm.connected = false
	// Commit a connected baseline first so the journal and the host
	// agree.
	if _, err := svc.Apply(context.Background(), cellular.Intent{SchemaVersion: cellular.SchemaVersion, Desired: cellular.IntentConnected}, "test", "connect"); err != nil {
		t.Fatalf("apply: %v", err)
	}
	confirmCellularTx(t, svc)
	// Now apply a disconnect and roll it back: the bearer must come
	// back because the captured evidence says it was connected.
	if _, err := svc.Apply(context.Background(), cellular.Intent{SchemaVersion: cellular.SchemaVersion, Desired: cellular.IntentDisconnected}, "test", "disconnect"); err != nil {
		t.Fatalf("apply: %v", err)
	}
	waitForCellularPhase(t, svc, "awaiting-confirmation")
	tx2, _, err := svc.Transaction()
	if err != nil || tx2 == nil || tx2.ID == "" {
		t.Fatalf("pending disconnect missing: %v", err)
	}
	if err := svc.Rollback(tx2.ID); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if !mm.connected {
		t.Fatal("rollback must restore the captured connected state")
	}
	_ = control
}

func TestCellularIPCAdmitsTransactions(t *testing.T) {
	dir := privateTestDir(t)
	mm := &statefulMM{scriptableMM: scriptableMM{
		responses: map[string][]byte{
			"-L --output-json":   modemInventoryJSON("0"),
			"-m 0 --output-json": []byte(mmDetailJSON),
		},
	}}
	control := NewModemControl(dir, mm)
	control.RequireSafeApply = true
	planFixture(t, dir, cellular.AuthNone)
	apply, err := NewCellularApplyService(filepath.Join(dir, "cellular-state"), control, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(apply.Close)
	h := NewHandler(nil)
	access := identity.ForwardedAccess{Secret: strings.Repeat("s", 48)}
	h.EnableModemControl(control, access)
	h.EnableCellularApply(apply)
	token := identity.ForwardedToken(access.Secret, identity.User{Username: "owner", Role: identity.Owner})

	doReq := func(method, path, body string) *http.Response {
		t.Helper()
		var rd io.Reader
		if body != "" {
			rd = strings.NewReader(body)
		}
		req := httptest.NewRequest(method, path, rd)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Result()
	}

	res := doReq(http.MethodPost, CellularPath+"/connect", `{"profile":"main"}`)
	defer res.Body.Close()
	if res.StatusCode != http.StatusAccepted {
		t.Fatalf("connect must be admitted with 202, got %d", res.StatusCode)
	}
	var body struct {
		Status        string `json:"status"`
		TransactionID string `json:"transactionId"`
	}
	_ = json.NewDecoder(res.Body).Decode(&body)
	if body.Status != "admitted" {
		t.Fatalf("connect must return admitted, got %+v", body)
	}
	res.Body.Close()
	waitForCellularPhase(t, apply, "awaiting-confirmation")
	// Status carries the transaction view.
	sres := doReq(http.MethodGet, CellularPath, "")
	sbody, _ := io.ReadAll(sres.Body)
	sres.Body.Close()
	var st cellular.Status
	if err := json.Unmarshal(sbody, &st); err != nil {
		t.Fatalf("status decode: %v", err)
	}
	if st.Transaction == nil || st.Transaction.Phase != "awaiting-confirmation" {
		t.Fatalf("status must surface the pending transaction, got %+v", st.Transaction)
	}
	if st.Desired != cellular.IntentDisconnected {
		t.Fatalf("a fresh journal commits the disconnected baseline, got %q", st.Desired)
	}
	// Confirm through IPC.
	cres := doReq(http.MethodPost, CellularPath+"/confirm", `{"transactionId":"`+st.Transaction.ID+`"}`)
	if cres.StatusCode != http.StatusOK {
		t.Fatalf("confirm must succeed, got %d", cres.StatusCode)
	}
	cres.Body.Close()
}
