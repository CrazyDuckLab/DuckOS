package api

import (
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
	"github.com/CrazyDuckLab/DuckOS/internal/vxlan"
)

// TestVxlanProductionChainEndToEnd pins the CA-008 wiring: the public
// /api/v1/vxlan surface reaches the already-implemented agent host and
// its Safe Apply transaction through the real Engine unix-socket chain,
// with the coarse gate mirroring the agent's own contract and the
// unwired transaction controller answering an honest fail-closed 503
// end to end.
func TestVxlanProductionChainEndToEnd(t *testing.T) {
	// The agent side: a real handler with the real VxlanHost over a
	// manager without a launcher (reads still work; there is no live
	// kernel state to observe here), authorized through the same
	// forwarded-token secret the public API signs with.
	host := agent.NewHandler(nil)
	mgr := vxlan.NewManager(t.TempDir(), nil)
	host.EnableVxlan(agent.NewVxlanHost(mgr, identity.ForwardedAccess{Secret: testAssertionKey}))
	sock := filepath.Join(shortTempDir(t), "vxlan.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: host}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })

	// The enrolled identity matrix.
	idDir := t.TempDir()
	if err := os.Chmod(idDir, 0o700); err != nil {
		t.Fatal(err)
	}
	identities, err := identity.Open(idDir)
	if err != nil {
		t.Fatal(err)
	}
	defer identities.Close()

	h := handler(t, engine.New(sock, "audit"))
	h.EnableIdentity(identities)
	if _, err := identities.Enroll("owner", "Synthetic audit password 2026!"); err != nil {
		t.Fatal(err)
	}
	ownerToken, _, err := identities.Login("owner", "Synthetic audit password 2026!", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := identities.CreateUser(ownerToken, "netadmin", "Synthetic audit password 2026!", identity.NetworkAdmin); err != nil {
		t.Fatal(err)
	}
	netToken, _, err := identities.Login("netadmin", "Synthetic audit password 2026!", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := identities.CreateUser(ownerToken, "reception", "Synthetic audit password 2026!", identity.Reception); err != nil {
		t.Fatal(err)
	}
	recToken, _, err := identities.Login("reception", "Synthetic audit password 2026!", "")
	if err != nil {
		t.Fatal(err)
	}

	request := func(method, path, token, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://127.0.0.1:8080"+path, strings.NewReader(body))
		r.Host = "127.0.0.1:8080"
		r.Header.Set("Origin", "http://127.0.0.1:8080")
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}

	// Status: the full chain renders the agent's desired/live document.
	w := request(http.MethodGet, "/api/v1/vxlan", ownerToken, "")
	if w.Code != http.StatusOK {
		t.Fatalf("GET status: %d body %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"schemaVersion"`) {
		t.Fatalf("GET status body %q", w.Body.String())
	}

	// Mutation: an authorized role reaches the agent, whose unwired
	// transaction controller refuses fail-closed (503
	// vxlan-unavailable) instead of pretending.
	w = request(http.MethodPut, "/api/v1/vxlan", netToken, `{"schemaVersion":1,"links":[]}`)
	if w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), "vxlan-unavailable") {
		t.Fatalf("PUT through the chain: %d body %s", w.Code, w.Body.String())
	}

	// The coarse gate mirrors the agent contract: a role without
	// network.write is refused at the public boundary (the gate's own
	// 401 problem document, before any proxying).
	w = request(http.MethodPut, "/api/v1/vxlan", recToken, `{"schemaVersion":1,"links":[]}`)
	if w.Code != http.StatusUnauthorized || !strings.Contains(w.Body.String(), "installation access token") {
		t.Fatalf("PUT as reception: %d body %s", w.Code, w.Body.String())
	}

	// Confirm rides the same chain and the same fail-closed surface.
	w = request(http.MethodPost, "/api/v1/vxlan/confirm", ownerToken, `{"id":"tx-1"}`)
	if w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), "vxlan-unavailable") {
		t.Fatalf("confirm through the chain: %d body %s", w.Code, w.Body.String())
	}
}
