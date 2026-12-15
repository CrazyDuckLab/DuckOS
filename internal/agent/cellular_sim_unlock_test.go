package agent

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/CrazyDuckLab/DuckOS/internal/identity"
)

// TestCellularIPCSIMUnlock pins the public agent IPC behavior of the
// SIM unlock routes: body-only secrets, ConfigureNetwork gate, honest
// refusal reasons, and no secret ever echoed back.
func TestCellularIPCSIMUnlock(t *testing.T) {
	mm := &scriptableMM{responses: map[string][]byte{
		"-m 0":             []byte(mmStatusReadySIM),
		"-L --output-json": modemInventoryJSON("0"),
	}}
	db := &fakeDBus{}
	control := NewModemControl(privateTestDir(t), mm)
	control.DBus = db
	h := NewHandler(nil)
	access := identity.ForwardedAccess{Secret: strings.Repeat("s", 48)}
	h.EnableModemControl(control, access)
	token := identity.ForwardedToken(access.Secret, identity.User{Username: "owner", Role: identity.Owner})

	doReq := func(method, path, body, tok string) *httptest.ResponseRecorder {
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
		return rec
	}

	t.Run("pin unlock goes to the D-Bus transport", func(t *testing.T) {
		rec := doReq(http.MethodPost, CellularPath+"/sim/pin", `{"pin":"4321"}`, token)
		if rec.Code != 200 {
			t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
		}
		if len(db.pins) != 1 || !strings.Contains(db.pins[0], "/SIM/0|4321") {
			t.Fatalf("pins = %v", db.pins)
		}
	})

	t.Run("puk unlock carries puk and new pin", func(t *testing.T) {
		rec := doReq(http.MethodPost, CellularPath+"/sim/puk", `{"puk":"12345678","newPin":"9876"}`, token)
		if rec.Code != 200 {
			t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
		}
		if len(db.puks) != 1 {
			t.Fatalf("puks = %v", db.puks)
		}
	})

	t.Run("requires ConfigureNetwork", func(t *testing.T) {
		before := len(db.pins)
		observe := identity.ForwardedToken(access.Secret, identity.User{Username: "guest", Role: identity.ReadOnly})
		rec := doReq(http.MethodPost, CellularPath+"/sim/pin", `{"pin":"4321"}`, observe)
		if rec.Code != 403 {
			t.Fatalf("status %d", rec.Code)
		}
		if len(db.pins) != before {
			t.Fatal("transport must not be called")
		}
	})

	t.Run("requires a body and rejects garbage", func(t *testing.T) {
		if rec := doReq(http.MethodPost, CellularPath+"/sim/pin", ``, token); rec.Code != 400 {
			t.Fatalf("empty body status %d", rec.Code)
		}
		if rec := doReq(http.MethodPost, CellularPath+"/sim/pin", `not-json`, token); rec.Code != 400 {
			t.Fatalf("garbage body status %d", rec.Code)
		}
		if rec := doReq(http.MethodPost, CellularPath+"/sim/pin", `{"pin":"4321"}`, token); rec.Code != 200 {
			t.Fatalf("valid body status %d", rec.Code)
		}
	})

	t.Run("GET is not allowed", func(t *testing.T) {
		rec := doReq(http.MethodGet, CellularPath+"/sim/pin", ``, token)
		if rec.Code != 405 {
			t.Fatalf("status %d", rec.Code)
		}
	})

	t.Run("refusal is the static secret-free reason", func(t *testing.T) {
		db.errPIN = errors.New("cellular: the SIM rejected the PIN (invalid)")
		defer func() { db.errPIN = nil }()
		rec := doReq(http.MethodPost, CellularPath+"/sim/pin", `{"pin":"0000"}`, token)
		if rec.Code != 422 {
			t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
		}
		var body struct {
			Status string `json:"status"`
			Reason string `json:"reason"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		if body.Status != "unlock-refused" || !strings.Contains(body.Reason, "rejected the PIN") {
			t.Fatalf("body %+v", body)
		}
	})
}
