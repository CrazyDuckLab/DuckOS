package api

import (
	"context"
	"encoding/json"
	"github.com/CrazyDuckLab/DuckOS/internal/agent"
	"github.com/CrazyDuckLab/DuckOS/internal/engine"
	"github.com/CrazyDuckLab/DuckOS/internal/identity"
	"github.com/CrazyDuckLab/DuckOS/internal/watchdog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Actual public API -> Engine -> Unix IPC -> production document stores.
// No radio/service mutation is authorized: production Safe Apply gates stay shut.
func TestUnifiedRadioAPIUsesActualRoutesIdentityAndDurableReadback(t *testing.T) {
	root, err := os.MkdirTemp("", "duck-radio-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(root)
	secret := strings.Repeat("s", 48)
	access := identity.ForwardedAccess{Secret: secret}
	ah := agent.NewHandler(nil)
	wifi := agent.NewWifiControlHost(root, nil, nil, agent.WifiProber{IwBinary: "/missing/iw"}, nil)
	wifi.Access = access
	wifi.RequireSafeApply = true
	ah.EnableWifi(wifi)
	modem := agent.NewModemControl(root, nil)
	modem.RequireSafeApply = true
	ah.EnableModemControl(modem, access)
	wd := watchdog.NewDurable(watchdog.Policy{}, time.Second, root)
	ah.EnableWatchdog(agent.NewWatchdogHost(wd, access))
	socket := filepath.Join(root, "a.sock")
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: ah}
	go func() { _ = server.Serve(ln) }()
	defer server.Close()
	h := handler(t, &testEngine{})
	h.engine = engine.New(socket, "test")
	h.EnableAgentAssertionKey(secret)
	if err := os.Mkdir(filepath.Join(root, "identity"), 0700); err != nil {
		t.Fatal(err)
	}
	auth, err := identity.Open(filepath.Join(root, "identity"))
	if err != nil {
		t.Fatal(err)
	}
	defer auth.Close()
	h.EnableIdentity(auth)
	const password = "Synthetic radio contract password 2026!"
	if _, err = auth.Enroll("owner", password); err != nil {
		t.Fatal(err)
	}
	owner, _, err := auth.Login("owner", password, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = auth.CreateUser(owner, "reader", password, identity.ReadOnly); err != nil {
		t.Fatal(err)
	}
	reader, _, err := auth.Login("reader", password, "")
	if err != nil {
		t.Fatal(err)
	}
	request := func(token, path, method, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://127.0.0.1:8080"+path, strings.NewReader(body))
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	wifiBody := `{"schemaVersion":"1","aps":[],"generated":0}`
	cellBody := `{"schemaVersion":"1","profiles":[],"generated":0}`
	for _, tc := range []struct {
		path, method, body, token string
		code                      int
	}{
		{"/api/v1/wifi", "GET", "", owner, 200},
		{"/api/v1/wifi/topology", "PUT", wifiBody, owner, 200},
		{"/api/v1/wifi/apply", "POST", "", owner, 501},
		{"/api/v1/wifi/topology", "PUT", wifiBody, reader, 401},
		{"/api/v1/cellular", "GET", "", reader, 200},
		{"/api/v1/cellular/plan", "PUT", cellBody, owner, 200},
		{"/api/v1/cellular/plan", "GET", "", reader, 200},
		{"/api/v1/cellular/plan", "PUT", cellBody, reader, 401},
		{"/api/v1/cellular/connect", "POST", `{}`, owner, 501},
		{"/api/v1/cellular/disconnect", "POST", "", owner, 501},
		{"/api/v1/cellular", "GET", "", "", 401},
		{"/api/v1/wifi?apply=1", "GET", "", owner, 400},
	} {
		t.Run(tc.method+tc.path+tc.token[:min(len(tc.token), 3)], func(t *testing.T) {
			w := request(tc.token, tc.path, tc.method, tc.body)
			if w.Code != tc.code {
				t.Fatalf("code=%d want=%d body=%s", w.Code, tc.code, w.Body.String())
			}
		})
	}
	w := request(reader, "/api/v1/watchdog", "GET", "")
	if w.Code != 200 {
		t.Fatalf("watchdog read: %d %s", w.Code, w.Body.String())
	}
	var report map[string]json.RawMessage
	if err := json.Unmarshal(w.Body.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if _, ok := report["safeMode"]; !ok {
		t.Fatal("watchdog endpoint returned a modem report")
	}
	st, err := wifi.Wifi(context.Background())
	if err != nil || st.ApplyAvailable {
		t.Fatalf("wifi production gate lost: %+v %v", st, err)
	}
	for _, file := range []string{"wifi-topology.json", "cellular-plan.json"} {
		if _, err := os.Stat(filepath.Join(root, file)); err != nil {
			t.Fatalf("draft not persisted: %s %v", file, err)
		}
	}
}
