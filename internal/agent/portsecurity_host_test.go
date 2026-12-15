package agent

// Agent-side tests for the port-security IPC surface (P012). The
// privileged launcher is a fake at the portsecLauncher seam; kernel
// behaviour is NOT claimed verified here — live qualification runs
// against the real duck-link-launcher and bridge(8).

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fakePortsecLauncher struct {
	avail   bool
	show    string
	fdb     string
	showErr error
	sets    []string
	setErr  map[string]error // "port/flag" -> error
	adds    []string
	dels    []string
}

func (f *fakePortsecLauncher) Available() bool { return f.avail }
func (f *fakePortsecLauncher) BrportShow(context.Context) (string, error) {
	return f.show, f.showErr
}
func (f *fakePortsecLauncher) FDBShow(context.Context) (string, error) {
	return f.fdb, nil
}
func (f *fakePortsecLauncher) BrportSet(_ context.Context, port, flag, value string) error {
	f.sets = append(f.sets, port+" "+flag+" "+value)
	if f.setErr != nil {
		if err := f.setErr[port+"/"+flag]; err != nil {
			return err
		}
	}
	return nil
}
func (f *fakePortsecLauncher) FDBAdd(_ context.Context, port, mac string) error {
	f.adds = append(f.adds, port+" "+mac)
	return nil
}
func (f *fakePortsecLauncher) FDBDel(_ context.Context, port, mac string) error {
	f.dels = append(f.dels, port+" "+mac)
	return nil
}

const portsecEvidenceJSON = `[
 {"ifname":"lan0","master":"br-lan","state":"forwarding","locked":true,"mab":false,
  "learning":false,"flood":false,"isolated":false,"guard":true},
 {"ifname":"lan1","master":"br-lan","state":"forwarding","locked":false,"mab":false,
  "learning":true,"flood":true,"isolated":false,"guard":false}
]`

const portsecFDBJSON = `[
 {"mac":"02:11:22:33:44:55","ifname":"lan0","state":"static","flags":[],"master":"br-lan"},
 {"mac":"aa:bb:cc:dd:ee:ff","ifname":"lan0","state":"permanent","flags":[],"master":"br-lan"},
 {"mac":"02:99:88:77:66:55","ifname":"lan1","state":"static","flags":[],"master":"br-lan"}
]`

func newPortsecTestHost(t *testing.T) (*PortSecurityHost, *fakePortsecLauncher) {
	t.Helper()
	h := NewPortSecurityHost(t.TempDir())
	fake := &fakePortsecLauncher{avail: true, show: portsecEvidenceJSON, fdb: portsecFDBJSON}
	h.client = fake
	h.Access = acmeTestAccess{}
	return h, fake
}

func portsecServe(t *testing.T, h *PortSecurityHost, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	var rdr *strings.Reader
	if body != "" {
		rdr = strings.NewReader(body)
	} else {
		rdr = strings.NewReader("")
	}
	req := httptest.NewRequest(method, path, rdr)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer test-token")
	rec := httptest.NewRecorder()
	h.ServePortSecurity(rec, req)
	return rec
}

func TestPortsecStatusHonestWhenNoLauncher(t *testing.T) {
	h, _ := newPortsecTestHost(t)
	h.client = &fakePortsecLauncher{avail: false}
	rec := portsecServe(t, h, "GET", PortSecurityPath, "")
	if rec.Code != 200 {
		t.Fatalf("GET: %d %s", rec.Code, rec.Body.String())
	}
	var st PortSecurityStatus
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if st.LauncherAvailable || st.Reason == "" {
		t.Fatalf("absent launcher must be stated honestly: %+v", st)
	}
}

func TestPortsecStatusWithEvidence(t *testing.T) {
	h, _ := newPortsecTestHost(t)
	rec := portsecServe(t, h, "GET", PortSecurityPath, "")
	if rec.Code != 200 {
		t.Fatalf("GET: %d %s", rec.Code, rec.Body.String())
	}
	var st PortSecurityStatus
	_ = json.Unmarshal(rec.Body.Bytes(), &st)
	if !st.LauncherAvailable {
		t.Fatalf("launcher must be available")
	}
	if len(st.Evidence) != 2 || st.Evidence[0].Port != "lan0" || !st.Evidence[0].Locked || !st.Evidence[0].Guard {
		t.Fatalf("evidence parse mismatch: %+v", st.Evidence)
	}
	// Static FDB entries only: the permanent entry stays out.
	if len(st.FDB) != 2 || st.FDB[0].MAC != "02:11:22:33:44:55" || st.FDB[1].MAC != "02:99:88:77:66:55" {
		t.Fatalf("static fdb parse mismatch: %+v", st.FDB)
	}
}

func TestPortsecPutValidation(t *testing.T) {
	h, _ := newPortsecTestHost(t)
	for name, body := range map[string]string{
		"bad-flag":  `{"port":"lan0","flags":{"firewall":"on"}}`,
		"bad-value": `{"port":"lan0","flags":{"locked":"true"}}`,
		"bad-mac":   `{"port":"lan0","flags":{},"allowedMacs":["nope"]}`,
		"no-port":   `{"port":"","flags":{}}`,
		"dup-mac":   `{"port":"lan0","flags":{},"allowedMacs":["02:11:22:33:44:55","02:11:22:33:44:55"]}`,
	} {
		rec := portsecServe(t, h, "PUT", PortSecurityPath, body)
		if rec.Code != 422 {
			t.Fatalf("%s: expected 422, got %d %s", name, rec.Code, rec.Body.String())
		}
	}
}

func TestPortsecPutUpsertAndPersist(t *testing.T) {
	h, _ := newPortsecTestHost(t)
	body := `{"port":"lan0","flags":{"locked":"on","guard":"on"},"allowedMacs":["02:11:22:33:44:55"]}`
	if rec := portsecServe(t, h, "PUT", PortSecurityPath, body); rec.Code != 200 {
		t.Fatalf("PUT: %d %s", rec.Code, rec.Body.String())
	}
	// Upsert replaces the entry for the same port.
	if rec := portsecServe(t, h, "PUT", PortSecurityPath, `{"port":"lan0","flags":{"locked":"off"}}`); rec.Code != 200 {
		t.Fatalf("PUT 2: %d %s", rec.Code, rec.Body.String())
	}
	raw, err := os.ReadFile(filepath.Join(h.dir, "port-security.json"))
	if err != nil {
		t.Fatalf("journal missing: %v", err)
	}
	if !strings.Contains(string(raw), `"locked": "off"`) || strings.Contains(string(raw), "02:11:22:33:44:55") {
		t.Fatalf("upsert must replace the entry: %s", raw)
	}
	st, err := os.Stat(filepath.Join(h.dir, "port-security.json"))
	if err != nil || st.Mode().Perm() != 0600 {
		t.Fatalf("journal must be 0600, got %v", err)
	}
}

func TestPortsecApplyReconciles(t *testing.T) {
	h, fake := newPortsecTestHost(t)
	portsecServe(t, h, "PUT", PortSecurityPath, `{"port":"lan0","flags":{"locked":"on","mab":"on"},"allowedMacs":["02:11:22:33:44:55"]}`)
	rec := portsecServe(t, h, "POST", PortSecurityPath+"/apply", "")
	if rec.Code != 200 {
		t.Fatalf("apply: %d %s", rec.Code, rec.Body.String())
	}
	want := []string{"lan0 locked on", "lan0 mab on", "lan0 02:11:22:33:44:55"}
	if len(fake.sets)+len(fake.adds) != 3 || fake.sets[0] != want[0] || fake.sets[1] != want[1] || fake.adds[0] != want[2] {
		t.Fatalf("apply order/commands mismatch: sets=%v adds=%v", fake.sets, fake.adds)
	}
}

func TestPortsecApplyPerPortFailureHonest(t *testing.T) {
	h, _ := newPortsecTestHost(t)
	portsecServe(t, h, "PUT", PortSecurityPath, `{"port":"lan0","flags":{"isolated":"on"}}`)
	portsecServe(t, h, "PUT", PortSecurityPath, `{"port":"lan1","flags":{"isolated":"on"}}`)
	// Replace the client: one port fails.
	h.client = &fakePortsecLauncher{
		avail: true, show: portsecEvidenceJSON, fdb: portsecFDBJSON,
		setErr: map[string]error{"lan0/isolated": errors.New("port disappeared")},
	}
	rec := portsecServe(t, h, "POST", PortSecurityPath+"/apply", "")
	if rec.Code != 200 {
		t.Fatalf("partial apply must still be 200: %d %s", rec.Code, rec.Body.String())
	}
	var resp map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	results, _ := resp["results"].(map[string]any)
	if !strings.Contains(results["lan0"].(string), "port disappeared") {
		t.Fatalf("per-port failure must be reported: %v", results)
	}
	if results["lan1"] != "applied" {
		t.Fatalf("healthy port must apply: %v", results)
	}
}

func TestPortsecApplyWithoutLauncher502(t *testing.T) {
	h, _ := newPortsecTestHost(t)
	h.client = &fakePortsecLauncher{avail: false}
	rec := portsecServe(t, h, "POST", PortSecurityPath+"/apply", "")
	if rec.Code != 502 {
		t.Fatalf("apply without launcher: %d %s", rec.Code, rec.Body.String())
	}
	var resp map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if resp["status"] != "apply-failed" || resp["reason"] == "" {
		t.Fatalf("honest refusal required: %s", rec.Body.String())
	}
}

func TestPortsecDelete(t *testing.T) {
	h, _ := newPortsecTestHost(t)
	portsecServe(t, h, "PUT", PortSecurityPath, `{"port":"lan0","flags":{"isolated":"on"}}`)
	if rec := portsecServe(t, h, "DELETE", PortSecurityPath+"/lan0", ""); rec.Code != 200 {
		t.Fatalf("DELETE: %d %s", rec.Code, rec.Body.String())
	}
	if rec := portsecServe(t, h, "DELETE", PortSecurityPath+"/lan0", ""); rec.Code != 404 {
		t.Fatalf("second DELETE must 404: %d %s", rec.Code, rec.Body.String())
	}
}

// TestPortsecApplyRevokesRemovedMACs pins the subtractive reconcile:
// a static FDB entry that the journal no longer lists on a managed
// port is deleted through the launcher, so allow-list revocation
// reaches the kernel. Entries on unmanaged ports are never touched.
func TestPortsecApplyRevokesRemovedMACs(t *testing.T) {
	h, fake := newPortsecTestHost(t)
	// Journal: lan0 allows only 02:11:22:33:44:55; the fake FDB also
	// carries a stale static 02:aa:aa:aa:aa:aa on lan0 and a static
	// entry on the unmanaged lan1 (no journal entry for lan1 here).
	fake.fdb = `[
	 {"mac":"02:11:22:33:44:55","ifname":"lan0","state":"static","flags":[],"master":"br-lan"},
	 {"mac":"02:aa:aa:aa:aa:aa","ifname":"lan0","state":"static","flags":[],"master":"br-lan"},
	 {"mac":"02:99:88:77:66:55","ifname":"lan1","state":"static","flags":[],"master":"br-lan"}
	]`
	portsecServe(t, h, "PUT", PortSecurityPath, `{"port":"lan0","flags":{"isolated":"on"},"allowedMACs":["02:11:22:33:44:55"]}`)
	if rec := portsecServe(t, h, "POST", PortSecurityPath+"/apply", ""); rec.Code != 200 {
		t.Fatalf("apply: %d %s", rec.Code, rec.Body.String())
	}
	deleted := strings.Join(fake.dels, ",")
	if !strings.Contains(deleted, "lan0 02:aa:aa:aa:aa:aa") {
		t.Fatalf("stale static entry must be revoked: %q", deleted)
	}
	if strings.Contains(deleted, "lan1") {
		t.Fatalf("unmanaged port must not be touched: %q", deleted)
	}
	// The desired MAC is re-added, never deleted.
	if strings.Contains(deleted, "02:11:22:33:44:55") {
		t.Fatalf("desired MAC must not be deleted: %q", deleted)
	}
}

// TestPortsecLockedWithoutAllowlistRefused pins the management
// lockout guard: locked=on with no allowed MAC blackholes the link.
func TestPortsecLockedWithoutAllowlistRefused(t *testing.T) {
	h, _ := newPortsecTestHost(t)
	rec := portsecServe(t, h, "PUT", PortSecurityPath, `{"port":"lan0","flags":{"locked":"on"}}`)
	if rec.Code != 422 {
		t.Fatalf("locked with empty allow-list must be refused: %d %s", rec.Code, rec.Body.String())
	}
	// With one allowed MAC the lock is admitted.
	if rec := portsecServe(t, h, "PUT", PortSecurityPath, `{"port":"lan0","flags":{"locked":"on"},"allowedMACs":["02:11:22:33:44:55"]}`); rec.Code != 200 {
		t.Fatalf("locked with an allow-list must be admitted: %d %s", rec.Code, rec.Body.String())
	}
}

func TestPortsecMutationsUnauthorized(t *testing.T) {
	h := NewPortSecurityHost(t.TempDir())
	for _, tc := range []struct{ method, path, body string }{
		{"PUT", PortSecurityPath, `{"port":"lan0","flags":{}}`},
		{"POST", PortSecurityPath + "/apply", ""},
		{"DELETE", PortSecurityPath + "/lan0", ""},
	} {
		rec := portsecServe(t, h, tc.method, tc.path, tc.body)
		if rec.Code != 503 {
			t.Fatalf("%s %s without access: %d %s", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}
	// Access present but no bearer token → 401.
	h.Access = acmeTestAccess{}
	req := httptest.NewRequest("PUT", PortSecurityPath, strings.NewReader(`{"port":"lan0","flags":{}}`))
	rec := httptest.NewRecorder()
	h.ServePortSecurity(rec, req)
	if rec.Code != 401 {
		t.Fatalf("PUT without bearer: %d %s", rec.Code, rec.Body.String())
	}
}

func TestPortsecReconcileOnStartRecordsNote(t *testing.T) {
	h, _ := newPortsecTestHost(t)
	h.client = &fakePortsecLauncher{avail: false}
	h.ReconcileOnStart()
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.lastApply == "" {
		t.Fatalf("reconcile must record the honest failure note")
	}
}
