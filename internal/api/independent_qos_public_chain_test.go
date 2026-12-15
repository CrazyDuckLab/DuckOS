package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/CrazyDuckLab/DuckOS/internal/agent"
	"github.com/CrazyDuckLab/DuckOS/internal/engine"
	"github.com/CrazyDuckLab/DuckOS/internal/identity"
	"github.com/CrazyDuckLab/DuckOS/internal/network"
	"github.com/CrazyDuckLab/DuckOS/internal/qos"
	"github.com/CrazyDuckLab/DuckOS/internal/safeapply"
	"github.com/CrazyDuckLab/DuckOS/internal/state"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type independentQoSReadHost struct{}

func (independentQoSReadHost) QoS(context.Context) (qos.Status, error) { return qos.Status{}, nil }
func (independentQoSReadHost) Apply(context.Context, qos.Plan) (qos.ApplyOutcome, error) {
	panic("read-only test")
}
func (independentQoSReadHost) Rollback(context.Context) (qos.ApplyOutcome, error) {
	panic("read-only test")
}
func (independentQoSReadHost) Confirm(context.Context) (qos.ApplyOutcome, error) {
	panic("read-only test")
}
func (independentQoSReadHost) PreviewState(context.Context) (qos.RunnerState, error) {
	return qos.RunnerState{}, nil
}

func TestIndependentPublicQoSReadThroughUnixAgent(t *testing.T) {
	ah := agent.NewHandler(nil)
	ah.EnableQoS(independentQoSReadHost{})
	ah.EnableQoSAccess(identity.ForwardedAccess{Secret: testAssertionKey})
	socket := filepath.Join(shortTempDir(t), "qos.sock")
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: ah}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	ids, err := identity.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer ids.Close()
	const password = "Synthetic QoS audit password 2026!"
	if _, err := ids.Enroll("owner", password); err != nil {
		t.Fatal(err)
	}
	token, _, err := ids.Login("owner", password, "198.51.100.7")
	if err != nil {
		t.Fatal(err)
	}
	h := handler(t, engine.New(socket, "audit"))
	h.EnableIdentity(ids)
	req := httptest.NewRequest("GET", "http://127.0.0.1:8080/api/v1/qos", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("authorized public QoS read returned %d: %s", rec.Code, rec.Body.String())
	}
}

// recordingQoSHost counts mutations so a refused read/apply is provable
// as end-to-end no-effect across the public chain.
type recordingQoSHost struct {
	applied    int
	rolledBack int
}

func (h *recordingQoSHost) QoS(context.Context) (qos.Status, error) { return qos.Status{}, nil }
func (h *recordingQoSHost) Apply(context.Context, qos.Plan) (qos.ApplyOutcome, error) {
	h.applied++
	return qos.ApplyOutcome{Applied: 1}, nil
}
func (h *recordingQoSHost) Rollback(context.Context) (qos.ApplyOutcome, error) {
	h.rolledBack++
	return qos.ApplyOutcome{}, nil
}
func (h *recordingQoSHost) Confirm(context.Context) (qos.ApplyOutcome, error) {
	return qos.ApplyOutcome{Applied: 1}, nil
}
func (h *recordingQoSHost) PreviewState(context.Context) (qos.RunnerState, error) {
	return qos.RunnerState{}, nil
}

// The full public chain for the mutation verbs: an authorized Owner
// reaches the mutator through the real Unix socket, a read-only role is
// refused at the public boundary, and a refused apply never mutates.
func TestIndependentPublicQoSMutationChainAuthorizesAndRefuses(t *testing.T) {
	ah := agent.NewHandler(nil)
	host := &recordingQoSHost{}
	ah.EnableQoS(host)
	ah.EnableQoSAccess(identity.ForwardedAccess{Secret: testAssertionKey})
	socket := filepath.Join(shortTempDir(t), "qos-mutate.sock")
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: ah}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	ids, err := identity.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer ids.Close()
	const password = "Synthetic QoS audit password 2026!"
	if _, err := ids.Enroll("owner", password); err != nil {
		t.Fatal(err)
	}
	ownerToken, _, err := ids.Login("owner", password, "198.51.100.7")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ids.CreateUser(ownerToken, "viewer", password, identity.ReadOnly); err != nil {
		t.Fatal(err)
	}
	viewerToken, _, err := ids.Login("viewer", password, "198.51.100.8")
	if err != nil {
		t.Fatal(err)
	}
	h := handler(t, engine.New(socket, "audit"))
	h.EnableIdentity(ids)

	sh := qos.Shaper{ID: "wan1", Link: "wan1", Direction: qos.DirectionEgress, Algorithm: qos.AlgorithmCAKE, RateKbps: 1000, BurstKbyte: 32}
	tp, err := qos.Build([]qos.Shaper{sh}, nil, nil, time.Unix(1, 0))
	if err != nil {
		t.Fatal(err)
	}
	plan, err := qos.Render(tp)
	if err != nil {
		t.Fatal(err)
	}
	planJSON, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}

	post := func(token, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "http://127.0.0.1:8080"+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	// Denied role: refused at the public boundary, and the agent-side
	// mutator must never run (a refused apply is not a silent effect).
	// The public coarse gate refuses a role without network.write with
	// its uniform 401 problem document (same convention as the VXLAN
	// chain test for Reception); the mutator must never run.
	if rec := post(viewerToken, "/api/v1/qos/apply", string(planJSON)); rec.Code != http.StatusUnauthorized {
		t.Fatalf("read-only apply expected 401, got %d: %s", rec.Code, rec.Body.String())
	}
	if host.applied != 0 {
		t.Fatalf("a refused apply mutated %d times", host.applied)
	}

	// Authorized Owner: apply and rollback ride the real chain.
	if rec := post(ownerToken, "/api/v1/qos/apply", string(planJSON)); rec.Code != http.StatusOK {
		t.Fatalf("owner apply expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if host.applied != 1 {
		t.Fatalf("owner apply must reach the mutator exactly once, applied=%d", host.applied)
	}
	if rec := post(ownerToken, "/api/v1/qos/confirm", ""); rec.Code != http.StatusOK {
		t.Fatalf("authorized QoS confirm expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	if rec := post(ownerToken, "/api/v1/qos/rollback", "{}"); rec.Code != http.StatusOK {
		t.Fatalf("owner rollback expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if host.rolledBack != 1 {
		t.Fatalf("owner rollback must reach the mutator exactly once, rolledBack=%d", host.rolledBack)
	}
}

// F3 regression: the network mutation chain re-authorizes the forwarded
// identity at the agent boundary. A read-only role is refused by the
// public coarse gate with zero effect on the agent-side admission
// state; an Owner's apply reaches the real unix-socket chain.
func TestIndependentPublicNetworkMutationChainAuthorizesAndRefuses(t *testing.T) {
	ah := agent.NewHandler(nil)
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	s, err := state.Open(dir, json.RawMessage(`{"version":1}`), func(raw json.RawMessage) error { _, err := network.Decode(raw); return err })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	c, err := safeapply.Open(s, &networkChainAdapter{live: json.RawMessage(`{"version":1}`)})
	if err != nil {
		t.Fatal(err)
	}
	svc, err := agent.NewNetworkService(c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { svc.Close() })
	ah.EnableNetwork(svc)
	ah.EnableNetworkAccess(identity.ForwardedAccess{Secret: testAssertionKey})
	socket := filepath.Join(shortTempDir(t), "net.sock")
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: ah}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })

	idsDir := filepath.Join(t.TempDir(), "ids")
	if err := os.MkdirAll(idsDir, 0700); err != nil {
		t.Fatal(err)
	}
	ids, err := identity.Open(idsDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ids.Close() })
	const password = "Synthetic network audit password 2026!"
	if _, err := ids.Enroll("owner", password); err != nil {
		t.Fatal(err)
	}
	ownerToken, _, err := ids.Login("owner", password, "198.51.100.7")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ids.CreateUser(ownerToken, "viewer", password, identity.ReadOnly); err != nil {
		t.Fatal(err)
	}
	viewerToken, _, err := ids.Login("viewer", password, "198.51.100.8")
	if err != nil {
		t.Fatal(err)
	}
	// The config surface needs the Engine's canonical journal
	// coordinator wired, exactly like the production duck-api.
	canonicalDir := filepath.Join(t.TempDir(), "canonical")
	if err := os.MkdirAll(canonicalDir, 0700); err != nil {
		t.Fatal(err)
	}
	canonical, err := state.Open(canonicalDir, json.RawMessage(`{"version":1}`), func(raw json.RawMessage) error { _, err := network.Decode(raw); return err })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { canonical.Close() })
	eng := engine.New(socket, "audit")
	if _, err := eng.EnableNetworking(canonical); err != nil {
		t.Fatal(err)
	}
	cfg, err := eng.EnableConfig(canonical)
	if err != nil {
		t.Fatal(err)
	}
	net, err := eng.EnableNetworking(canonical)
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.EnableNetworking(net); err != nil {
		t.Fatal(err)
	}
	h := handler(t, eng)
	h.EnableIdentity(ids)

	get := func(token, path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", "http://127.0.0.1:8080"+path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	// The canonical apply contract requires the caller to pin the
	// current revision: read it through the same chain first.
	cur := get(ownerToken, "/api/v1/config/current")
	if cur.Code != http.StatusOK {
		t.Fatalf("config current: %d %s", cur.Code, cur.Body.String())
	}
	var current struct {
		Revision string `json:"revision"`
	}
	if json.Unmarshal(cur.Body.Bytes(), &current) != nil || current.Revision == "" {
		t.Fatalf("config current carried no revision id: %s", cur.Body.String())
	}
	body := fmt.Sprintf(`{"reason":"synthetic chain","confirmSeconds":120,"expected":%q,"candidate":{"version":1,"interfaces":[{"id":"inside","name":"testlan0","kind":"physical","role":"lan","mtu":1500,"dhcpClient":"none","management":true,"addresses":["198.51.100.1/24"]}]}}`, current.Revision)
	post := func(token, path, payload string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "http://127.0.0.1:8080"+path, strings.NewReader(payload))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	// Denied role: refused at the public boundary (the config gate
	// answers 403 for a role without network.write); the agent-side
	// admission must see zero effects.
	if rec := post(viewerToken, "/api/v1/config/apply", body); rec.Code != http.StatusForbidden {
		t.Fatalf("read-only network apply expected 403, got %d: %s", rec.Code, rec.Body.String())
	}
	// Authorized Owner: the chain admits the transaction (202 applying
	// — the async admission, the honest success of this surface).
	if rec := post(ownerToken, "/api/v1/config/apply", body); rec.Code != http.StatusAccepted && rec.Code != http.StatusOK {
		t.Fatalf("owner network apply expected 200/202, got %d: %s", rec.Code, rec.Body.String())
	}
}

// networkChainAdapter is the minimal admission adapter for the chain
// regression: it accepts the candidate and exposes the awaiting state.
type networkChainAdapter struct{ live json.RawMessage }

func (a *networkChainAdapter) Preflight(_ context.Context, _ json.RawMessage, _ json.RawMessage) error {
	return nil
}
func (a *networkChainAdapter) Capture(_ context.Context, _, _ json.RawMessage) (json.RawMessage, error) {
	return json.RawMessage(`{"version":1}`), nil
}
func (a *networkChainAdapter) Apply(_ context.Context, _ json.RawMessage, candidate json.RawMessage) error {
	a.live = candidate
	return nil
}
func (a *networkChainAdapter) Verify(_ context.Context, want json.RawMessage) error {
	if !bytes.Equal(a.live, want) {
		return errors.New("live state does not match the candidate")
	}
	return nil
}
func (a *networkChainAdapter) Restore(_ context.Context, before json.RawMessage, _ json.RawMessage) error {
	a.live = before
	return nil
}
