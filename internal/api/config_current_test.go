package api

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CrazyDuckLab/DuckOS/internal/agent"
	"github.com/CrazyDuckLab/DuckOS/internal/engine"
	"github.com/CrazyDuckLab/DuckOS/internal/identity"
	"github.com/CrazyDuckLab/DuckOS/internal/network"
	"github.com/CrazyDuckLab/DuckOS/internal/state"
)

// Real public Handler -> Engine/Networking -> Unix IPC, with an explicitly
// synthetic Agent status source. This verifies the schema/RBAC, not packet flow.
func TestNetworkCurrentReadbackUsesTypedConfigAndRoleBoundary(t *testing.T) {
	root, err := os.MkdirTemp("", "duck-cfg-read-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(root)
	for _, name := range []string{"journal", "identity"} {
		if err := os.Mkdir(filepath.Join(root, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	raw := json.RawMessage(`{"version":1,"interfaces":[{"id":"inside","name":"testlan0","role":"lan","kind":"physical","mtu":1500,"dhcpClient":"none","management":true,"addresses":["198.51.100.1/24"]}],"dns":{"upstreams":["192.0.2.53"],"records":[]}}`)
	store, err := state.Open(filepath.Join(root, "journal"), raw, func(raw json.RawMessage) error { _, err := network.Decode(raw); return err })
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	snapshot, err := store.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	socket := filepath.Join(root, "a.sock")
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != agent.NetworkPrefix+"status" || r.Method != "GET" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(agent.NetworkStatus{Version: 1, Current: snapshot.Current, Startup: "ready", Router: &network.RouterServiceStatus{Available: true}})
	})}
	go func() { _ = server.Serve(ln) }()
	defer server.Close()
	e := engine.New(socket, "test")
	n, err := e.EnableNetworking(store)
	if err != nil {
		t.Fatal(err)
	}
	defer n.Close()
	cfg, err := e.EnableConfig(store)
	if err != nil {
		t.Fatal(err)
	}
	defer cfg.Close()
	if err := cfg.EnableNetworking(n); err != nil {
		t.Fatal(err)
	}
	h := handler(t, &testEngine{})
	h.engine = e
	auth, err := identity.Open(filepath.Join(root, "identity"))
	if err != nil {
		t.Fatal(err)
	}
	defer auth.Close()
	h.EnableIdentity(auth)
	const password = "Synthetic config readback password 2026!"
	if _, err := auth.Enroll("owner", password); err != nil {
		t.Fatal(err)
	}
	owner, _, err := auth.Login("owner", password, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := auth.CreateUser(owner, "reader", password, identity.ReadOnly); err != nil {
		t.Fatal(err)
	}
	reader, _, err := auth.Login("reader", password, "")
	if err != nil {
		t.Fatal(err)
	}
	request := func(token, path, method, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://127.0.0.1:8080"+path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	for _, path := range []string{"/api/v1/config/current", "/api/v1/config"} {
		w := request(owner, path, "GET", "")
		if w.Code != 200 {
			t.Fatalf("current config readback failed: %d %s", w.Code, w.Body.String())
		}
		var current engine.CurrentNetworkConfig
		if err := json.Unmarshal(w.Body.Bytes(), &current); err != nil {
			t.Fatal(err)
		}
		if current.Revision != snapshot.Current.ID || !current.Reconciled || current.Startup != "ready" || current.Router == nil || !current.Router.Available || len(current.Configuration.Interfaces) != 1 {
			t.Fatalf("readback contract mismatch: %+v", current)
		}
		if strings.Contains(w.Body.String(), `"actor"`) || strings.Contains(w.Body.String(), `"recovery"`) {
			t.Fatal("raw journal metadata leaked")
		}
		if w := request(reader, path, "GET", ""); w.Code != 403 {
			t.Fatal("observer read private network configuration", w.Code)
		}
	}
	if w := request(reader, "/api/v1/config/status", "GET", ""); w.Code != 200 || strings.Contains(w.Body.String(), `"configuration"`) {
		t.Fatal("metadata-only observer status contract changed")
	}
	for _, tc := range []struct {
		path, method, body string
		code               int
	}{{"/api/v1/config/current?raw=1", "GET", "", 400}, {"/api/v1/config/current", "POST", "", 405}, {"/api/v1/config/current", "GET", "{}", 400}} {
		if w := request(owner, tc.path, tc.method, tc.body); w.Code != tc.code {
			t.Fatalf("unsafe read accepted: %+v -> %d", tc, w.Code)
		}
	}
}
