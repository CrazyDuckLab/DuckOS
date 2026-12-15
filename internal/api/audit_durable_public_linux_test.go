//go:build linux

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/CrazyDuckLab/DuckOS/internal/agent"
	"github.com/CrazyDuckLab/DuckOS/internal/engine"
	"github.com/CrazyDuckLab/DuckOS/internal/identity"
	"github.com/CrazyDuckLab/DuckOS/internal/qos"
)

// Only the tc transport is simulated. The agent, runner, journal and HTTP
// handlers are the same implementations used by the product.
type auditTCState struct {
	mu   sync.Mutex
	root map[string]any
}

func (f *auditTCState) Observe(context.Context, string) (json.RawMessage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	root := f.root
	if root == nil {
		root = map[string]any{"kind": "noqueue", "handle": "0:"}
	}
	return json.Marshal(map[string]any{"qdisc": []any{root}, "class": []any{}, "filter": []any{}})
}
func (f *auditTCState) Run(ctx context.Context, args []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(args) >= 3 && args[0] == "tc" && args[1] == "qdisc" && args[2] == "del" {
		f.root = nil
		return nil
	}
	if len(args) < 9 || args[0] != "tc" || args[1] != "qdisc" {
		return fmt.Errorf("unexpected tc fixture operation: %q", args)
	}
	f.root = map[string]any{"kind": args[8], "handle": args[7], "options": append([]string(nil), args[9:]...)}
	return nil
}

func TestAuditPublicQoSDurableApplyPendingConfirmCommitted(t *testing.T) {
	runner, err := qos.OpenOwnedRunner(t.TempDir(), &auditTCState{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = runner.Close() })
	host, err := agent.NewQoSHost(func() (*qos.Controller, error) { return qos.NewController(runner) })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = host.Close() })
	ah := agent.NewHandler(nil)
	ah.EnableQoS(host)
	ah.EnableQoSAccess(identity.ForwardedAccess{Secret: testAssertionKey})
	socket := filepath.Join(shortTempDir(t), "qos-durable.sock")
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: ah}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	ids, err := identity.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer ids.Close()
	const password = "Synthetic QoS acceptance password 2026!"
	if _, err := ids.Enroll("owner", password); err != nil {
		t.Fatal(err)
	}
	token, _, err := ids.Login("owner", password, "198.51.100.7")
	if err != nil {
		t.Fatal(err)
	}
	api := handler(t, engine.New(socket, "audit"))
	api.EnableIdentity(ids)
	request := func(method, path string, body []byte) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://127.0.0.1:8080"+path, bytes.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+token)
		if body != nil {
			r.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		api.ServeHTTP(rec, r)
		return rec
	}
	read := func() qos.Status {
		t.Helper()
		resp := request(http.MethodGet, "/api/v1/qos", nil)
		if resp.Code != http.StatusOK {
			t.Fatalf("QoS GET: %d %s", resp.Code, resp.Body.String())
		}
		var st qos.Status
		if err := json.Unmarshal(resp.Body.Bytes(), &st); err != nil {
			t.Fatal(err)
		}
		return st
	}
	plan := qos.Plan{SchemaVersion: qos.SchemaVersion, Steps: []qos.Step{
		{Kind: qos.StepQdisc, Link: "test0", Parent: "root", Handle: "1:", Args: []string{"fq_codel", "limit", "1000"}},
	}}
	raw, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	applied := request(http.MethodPost, "/api/v1/qos/apply", raw)
	pending := read()
	if applied.Code != http.StatusOK {
		t.Fatalf("public Apply returned %d with journal pending=%v: %s", applied.Code, pending.Pending != nil, applied.Body.String())
	}
	if pending.Pending == nil || !pending.Pending.AwaitingConfirm || pending.HasShapers != 0 {
		t.Fatalf("expected first pending with no committed shaper, got %+v", pending)
	}
	confirmed := request(http.MethodPost, "/api/v1/qos/confirm", nil)
	if confirmed.Code != http.StatusOK {
		t.Fatalf("QoS Confirm: %d %s", confirmed.Code, confirmed.Body.String())
	}
	committed := read()
	if committed.Pending != nil || committed.HasShapers != 1 {
		t.Fatalf("expected one committed shaper and no pending, got %+v", committed)
	}
}
